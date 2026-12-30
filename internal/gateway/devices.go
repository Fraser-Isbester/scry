// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package gateway

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	devicesDirName  = "devices"
	pairingsDirName = "pairings"
	recordExt       = ".json"
	storeDirPerm    = 0o700
	storeFilePerm   = 0o600

	// PairingTTL is how long a pairing code can be used.
	PairingTTL = 10 * time.Minute

	// Ten symbols of 32 are 50 bits. Within PairingTTL that is out of reach of
	// guessing over the network, which is why there is no attempt counter.
	codeLen      = 10
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	maxDeviceName = 64
)

// Access is what a paired device may do.
type Access string

const (
	// AccessViewer only reads.
	AccessViewer Access = "viewer"
	// AccessOperator also prompts the agent and answers its approvals.
	AccessOperator Access = "operator"
)

var (
	// ErrBadCode is returned for a pairing code that is unknown, used or expired.
	ErrBadCode = errors.New("pairing code is wrong, used or expired")
	// ErrUnknownDevice is returned for a device that is not paired.
	ErrUnknownDevice = errors.New("device is not paired")

	deviceIDRe = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// Device is a paired phone.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Access    Access    `json:"access"`
	CreatedAt time.Time `json:"createdAt"`
}

type deviceRecord struct {
	Device

	TokenHash string `json:"tokenHash"`
}

type pairingRecord struct {
	Access    Access    `json:"access"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// DeviceStore keeps paired devices and unused pairing codes on disk.
//
// `scry devices` and the daemon are separate processes that share it. Every
// record is its own file, so neither needs a lock: a code is spent by whoever
// removes its file, and a device is revoked once its file is gone. Only hashes
// of codes and tokens are written.
type DeviceStore struct {
	dir string
	now func() time.Time
}

// NewDeviceStore returns the store in dir. The directory is made on first write.
func NewDeviceStore(dir string) *DeviceStore {
	return &DeviceStore{dir: dir, now: time.Now}
}

// StoreDir returns where the daemon on a socket keeps its phones, under
// $XDG_STATE_HOME/scry/gateway, usually ~/.local/state/scry/gateway. Each daemon
// has its own: one may serve other clusters, or have fewer limits, than another
// that a phone was paired with.
func StoreDir(socketPath string) (string, error) {
	abs, err := filepath.Abs(socketPath)
	if err != nil {
		return "", fmt.Errorf("find the daemon's socket: %w", err)
	}
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the state directory: %w", err)
		}
		stateHome = filepath.Join(home, ".local", "state")
	}

	sum := sha256.Sum256([]byte(abs))

	return filepath.Join(stateHome, "scry", "gateway", hex.EncodeToString(sum[:8])), nil
}

// NewPairing makes a single-use code that grants access until PairingTTL passes.
func (s *DeviceStore) NewPairing(access Access) (string, error) {
	if access != AccessViewer && access != AccessOperator {
		return "", fmt.Errorf("unknown access %q", access)
	}
	s.sweepPairings()

	raw := make([]byte, codeLen)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("make pairing code: %w", err)
	}
	for i, b := range raw {
		// 256 is a multiple of the alphabet's 32 symbols, so this is unbiased.
		raw[i] = codeAlphabet[int(b)%len(codeAlphabet)]
	}
	code := string(raw)

	rec := pairingRecord{Access: access, ExpiresAt: s.now().Add(PairingTTL)}
	if err := s.write(pairingsDirName, hash(code), rec); err != nil {
		return "", err
	}

	return code[:codeLen/2] + "-" + code[codeLen/2:], nil
}

// Pair spends a code and returns the new device with its token. The token
// cannot be read again.
func (s *DeviceStore) Pair(code, name string) (dev Device, token string, err error) {
	path := s.path(pairingsDirName, hash(normalizeCode(code)))
	var p pairingRecord
	if readErr := readRecord(path, &p); readErr != nil {
		if errors.Is(readErr, fs.ErrNotExist) {
			return Device{}, "", ErrBadCode
		}
		return Device{}, "", readErr
	}
	// Of two phones with one code, only the one whose removal succeeds has it.
	if rmErr := os.Remove(path); rmErr != nil {
		if errors.Is(rmErr, fs.ErrNotExist) {
			return Device{}, "", ErrBadCode
		}
		return Device{}, "", fmt.Errorf("spend pairing code: %w", rmErr)
	}
	if s.now().After(p.ExpiresAt) {
		return Device{}, "", ErrBadCode
	}

	raw := make([]byte, 6+32)
	if _, err := rand.Read(raw); err != nil {
		return Device{}, "", fmt.Errorf("make device token: %w", err)
	}
	dev = Device{
		ID:        hex.EncodeToString(raw[:6]),
		Name:      cleanName(name),
		Access:    p.Access,
		CreatedAt: s.now().UTC(),
	}
	secret := hex.EncodeToString(raw[6:])
	if err := s.write(devicesDirName, dev.ID, deviceRecord{Device: dev, TokenHash: hash(secret)}); err != nil {
		return Device{}, "", err
	}

	return dev, dev.ID + "." + secret, nil
}

// Authenticate returns the device a token belongs to. It reads the disk every
// time, so a revoked device is out at its next request.
func (s *DeviceStore) Authenticate(token string) (Device, error) {
	id, secret, ok := strings.Cut(token, ".")
	if !ok || !deviceIDRe.MatchString(id) {
		return Device{}, ErrUnknownDevice
	}
	var rec deviceRecord
	if err := readRecord(s.path(devicesDirName, id), &rec); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Device{}, ErrUnknownDevice
		}
		return Device{}, err
	}
	if subtle.ConstantTimeCompare([]byte(hash(secret)), []byte(rec.TokenHash)) != 1 {
		return Device{}, ErrUnknownDevice
	}

	return rec.Device, nil
}

// List returns the paired devices, oldest first.
func (s *DeviceStore) List() ([]Device, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, devicesDirName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list devices: %w", err)
	}
	devs := make([]Device, 0, len(entries))
	for _, e := range entries {
		id, isRecord := strings.CutSuffix(e.Name(), recordExt)
		if !isRecord || !deviceIDRe.MatchString(id) {
			continue
		}
		var rec deviceRecord
		if err := readRecord(s.path(devicesDirName, id), &rec); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		devs = append(devs, rec.Device)
	}
	slices.SortFunc(devs, func(a, b Device) int { return a.CreatedAt.Compare(b.CreatedAt) })

	return devs, nil
}

// Revoke unpairs a device.
func (s *DeviceStore) Revoke(id string) error {
	if !deviceIDRe.MatchString(id) {
		return ErrUnknownDevice
	}
	if err := os.Remove(s.path(devicesDirName, id)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrUnknownDevice
		}
		return fmt.Errorf("revoke device: %w", err)
	}

	return nil
}

func (s *DeviceStore) sweepPairings() {
	entries, err := os.ReadDir(filepath.Join(s.dir, pairingsDirName))
	if err != nil {
		return
	}
	for _, e := range entries {
		path := filepath.Join(s.dir, pairingsDirName, e.Name())
		var p pairingRecord
		if readRecord(path, &p) == nil && s.now().After(p.ExpiresAt) {
			_ = os.Remove(path)
		}
	}
}

func (s *DeviceStore) path(kind, id string) string {
	return filepath.Join(s.dir, kind, id+recordExt)
}

// write puts a record in place whole, so a reader never sees half of one.
func (s *DeviceStore) write(kind, id string, rec any) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode record: %w", err)
	}
	dir := filepath.Join(s.dir, kind)
	if err = os.MkdirAll(dir, storeDirPerm); err != nil {
		return fmt.Errorf("create %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".new-*") // CreateTemp makes it 0600.
	if err != nil {
		return fmt.Errorf("write record: %w", err)
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(storeFilePerm), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write record: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path(kind, id)); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write record: %w", err)
	}

	return nil
}

func readRecord(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("read %q: %w", path, err)
	}

	return nil
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))
}

func cleanName(name string) string {
	if name = cleanLine(name, maxDeviceName); name == "" {
		return "unnamed phone"
	}

	return name
}

// cleanLine cuts text from a phone to size, and keeps control sequences out of
// the terminals that will show it.
func cleanLine(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r < 0xa0) || (r >= 0x200b && r <= 0x202e) || (r >= 0x2060 && r <= 0x206f) || r == 0xfeff {
			return -1
		}
		return r
	}, s)
	if rr := []rune(s); len(rr) > limit {
		s = string(rr[:limit])
	}

	return strings.TrimSpace(s)
}
