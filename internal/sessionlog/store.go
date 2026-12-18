// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package sessionlog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/slogs"
)

const (
	dirPerm      = 0o700
	filePerm     = 0o600
	fileExt      = ".jsonl"
	subChanDepth = 64
)

var (
	// ErrInvalidSessionID is returned when a session ID is empty or contains
	// characters unsafe for a filename inside the store directory.
	ErrInvalidSessionID = errors.New("invalid session id")

	// ErrStoreClosed is returned when mutating a closed Store.
	ErrStoreClosed = errors.New("session store is closed")
)

// DefaultDir returns the default directory for session logs under
// $XDG_STATE_HOME/bosun/sessions (falling back to ~/.local/state/bosun/sessions).
func DefaultDir() string {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return filepath.Join(".", "bosun", "sessions")
		}
		stateHome = filepath.Join(home, ".local", "state")
	}

	return filepath.Join(stateHome, "bosun", "sessions")
}

// Store persists per-session append-only JSONL event logs, maintains folded
// in-memory SessionSnapshots, and fans out replay-then-live updates.
type Store struct {
	dir  string
	root *os.Root
	now  func() time.Time

	mu          sync.RWMutex
	closed      bool
	done        chan struct{}
	sessions    map[string]*sessionState
	sessionSubs map[string]map[*queueSub[Event]]struct{}
	allSubs     map[*queueSub[SessionSnapshot]]struct{}
}

type sessionState struct {
	snap   SessionSnapshot
	events []Event
	file   *os.File
}

// NewStore opens or creates a session log store rooted at dir and replays any
// existing *.jsonl session files into memory. A truncated trailing JSON line
// from an unclean shutdown is logged and truncated back to the last valid line.
func NewStore(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("session store dir must not be empty")
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create session store dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open session store root: %w", err)
	}

	s := &Store{
		dir:         dir,
		root:        root,
		now:         time.Now,
		done:        make(chan struct{}),
		sessions:    make(map[string]*sessionState),
		sessionSubs: make(map[string]map[*queueSub[Event]]struct{}),
		allSubs:     make(map[*queueSub[SessionSnapshot]]struct{}),
	}

	if loadErr := s.loadExisting(); loadErr != nil {
		_ = root.Close()
		return nil, loadErr
	}

	return s, nil
}

// Dir returns the backing directory of the store.
func (s *Store) Dir() string {
	return s.dir
}

// Close closes all open session log files and terminates active subscribers.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.done)

	var errs []error
	for _, st := range s.sessions {
		if st.file != nil {
			if err := st.file.Close(); err != nil {
				errs = append(errs, err)
			}
			st.file = nil
		}
	}
	for _, subs := range s.sessionSubs {
		for sub := range subs {
			sub.close()
		}
	}
	for sub := range s.allSubs {
		sub.close()
	}
	s.sessionSubs = make(map[string]map[*queueSub[Event]]struct{})
	s.allSubs = make(map[*queueSub[SessionSnapshot]]struct{})
	s.mu.Unlock()

	if err := s.root.Close(); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

// Append assigns the next monotonic sequence number for sessionID, appends one
// JSON line to <sessionID>.jsonl, fsyncs durable transitions, updates the
// in-memory snapshot, and fans out to subscribers.
func (s *Store) Append(sessionID string, kind EventKind, payload any) (Event, error) {
	if err := validateSessionID(sessionID); err != nil {
		return Event{}, err
	}
	if !kind.Valid() {
		return Event{}, fmt.Errorf("%w: %q", ErrUnknownEventKind, kind)
	}
	raw, err := encodePayload(payload)
	if err != nil {
		return Event{}, err
	}
	raw = RedactJSON(raw)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return Event{}, ErrStoreClosed
	}

	st := s.sessions[sessionID]
	var nextSeq uint64 = 1
	var nextSnap SessionSnapshot
	if st != nil {
		nextSeq = st.snap.LastSeq + 1
		nextSnap = st.snap.Clone()
	}

	ev := Event{
		Seq:       nextSeq,
		SessionID: sessionID,
		Time:      s.now().UTC(),
		Kind:      kind,
		Payload:   raw,
	}
	if applyErr := nextSnap.Apply(&ev); applyErr != nil {
		return Event{}, applyErr
	}

	line, err := json.Marshal(ev)
	if err != nil {
		return Event{}, fmt.Errorf("marshal event: %w", err)
	}
	line = append(line, '\n')

	if st == nil {
		st = &sessionState{}
		s.sessions[sessionID] = st
	}
	if st.file == nil {
		f, openErr := s.root.OpenFile(sessionFileName(sessionID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, filePerm)
		if openErr != nil {
			return Event{}, fmt.Errorf("open session log %q: %w", sessionID, openErr)
		}
		st.file = f
	}
	if _, writeErr := st.file.Write(line); writeErr != nil {
		return Event{}, fmt.Errorf("write session log %q: %w", sessionID, writeErr)
	}
	if kind.Durable() {
		if syncErr := st.file.Sync(); syncErr != nil {
			return Event{}, fmt.Errorf("sync session log %q: %w", sessionID, syncErr)
		}
	}

	st.snap = nextSnap
	st.events = append(st.events, ev.Clone())

	for sub := range s.sessionSubs[sessionID] {
		sub.push(ev.Clone())
	}
	for sub := range s.allSubs {
		sub.push(nextSnap.Clone())
	}

	return ev.Clone(), nil
}

// ReadSince returns all events for sessionID with Seq strictly greater than
// sinceSeq in ascending sequence order.
func (s *Store) ReadSince(sessionID string, sinceSeq uint64) ([]Event, error) {
	if err := validateSessionID(sessionID); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	st := s.sessions[sessionID]
	if st == nil {
		return nil, nil
	}

	return cloneEventsSince(st.events, sinceSeq), nil
}

// Snapshot returns the current folded SessionSnapshot for sessionID.
func (s *Store) Snapshot(sessionID string) (SessionSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st := s.sessions[sessionID]
	if st == nil {
		return SessionSnapshot{}, false
	}

	return st.snap.Clone(), true
}

// ListSnapshots returns cloned snapshots of all known sessions ordered by
// CreatedAt ascending, then ID ascending.
func (s *Store) ListSnapshots() []SessionSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.sortedSnapshotsLocked()
}

// SubscribeSession returns a channel that first replays all existing events for
// sessionID with Seq > sinceSeq and then streams live appended events until ctx
// is canceled or the store is closed.
func (s *Store) SubscribeSession(ctx context.Context, sessionID string, sinceSeq uint64) <-chan Event {
	out := make(chan Event, subChanDepth)
	if ctx.Err() != nil || validateSessionID(sessionID) != nil {
		close(out)
		return out
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		close(out)
		return out
	}

	var initial []Event
	if st := s.sessions[sessionID]; st != nil {
		initial = cloneEventsSince(st.events, sinceSeq)
	}
	sub := newQueueSub(initial)
	if s.sessionSubs[sessionID] == nil {
		s.sessionSubs[sessionID] = make(map[*queueSub[Event]]struct{})
	}
	s.sessionSubs[sessionID][sub] = struct{}{}
	done := s.done
	s.mu.Unlock()

	go sub.drain(ctx, done, out, func() {
		s.mu.Lock()
		if subs := s.sessionSubs[sessionID]; subs != nil {
			delete(subs, sub)
			if len(subs) == 0 {
				delete(s.sessionSubs, sessionID)
			}
		}
		s.mu.Unlock()
	})

	return out
}

// SubscribeAll returns a channel that first emits the current snapshots of all
// known sessions and then streams updated SessionSnapshots on every append
// until ctx is canceled or the store is closed.
func (s *Store) SubscribeAll(ctx context.Context) <-chan SessionSnapshot {
	out := make(chan SessionSnapshot, subChanDepth)
	if ctx.Err() != nil {
		close(out)
		return out
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		close(out)
		return out
	}

	initial := s.sortedSnapshotsLocked()
	sub := newQueueSub(initial)
	s.allSubs[sub] = struct{}{}
	done := s.done
	s.mu.Unlock()

	go sub.drain(ctx, done, out, func() {
		s.mu.Lock()
		delete(s.allSubs, sub)
		s.mu.Unlock()
	})

	return out
}

func (s *Store) sortedSnapshotsLocked() []SessionSnapshot {
	snaps := make([]SessionSnapshot, 0, len(s.sessions))
	for _, st := range s.sessions {
		snaps = append(snaps, st.snap.Clone())
	}
	sort.Slice(snaps, func(i, j int) bool {
		if c := snaps[i].CreatedAt.Compare(snaps[j].CreatedAt); c != 0 {
			return c < 0
		}

		return snaps[i].ID < snaps[j].ID
	})

	return snaps
}

func (s *Store) loadExisting() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read session store dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), fileExt) {
			continue
		}
		sessionID := strings.TrimSuffix(entry.Name(), fileExt)
		if idErr := validateSessionID(sessionID); idErr != nil {
			slog.Warn("skipping session log with invalid filename",
				slogs.Path, entry.Name(),
				slogs.Error, idErr,
			)
			continue
		}

		st, loadErr := s.loadSessionFile(entry.Name(), sessionID)
		if loadErr != nil {
			return loadErr
		}
		if st != nil {
			s.sessions[sessionID] = st
		}
	}

	return nil
}

func (s *Store) loadSessionFile(fileName, sessionID string) (*sessionState, error) {
	f, err := s.root.Open(fileName)
	if err != nil {
		return nil, fmt.Errorf("open session log %q: %w", fileName, err)
	}

	reader := bufio.NewReader(f)
	var (
		events       []Event
		snap         SessionSnapshot
		validOffset  int64
		lineNum      int
		needsHealEOF bool
	)

	for {
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			_ = f.Close()
			return nil, fmt.Errorf("read session log %q line %d: %w", fileName, lineNum+1, readErr)
		}
		if len(line) == 0 && errors.Is(readErr, io.EOF) {
			break
		}

		lineNum++
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			validOffset += int64(len(line))
			if errors.Is(readErr, io.EOF) {
				break
			}
			continue
		}

		ev, parseErr := decodeAndValidateEvent(trimmed, sessionID)
		if parseErr != nil {
			if isTrailingLine(reader, readErr) {
				slog.Warn("ignoring truncated trailing session log line",
					slogs.Path, fileName,
					slogs.Index, lineNum,
					slogs.Error, parseErr,
				)
				needsHealEOF = true
				break
			}
			_ = f.Close()
			return nil, fmt.Errorf("corrupt session log %q line %d: %w", fileName, lineNum, parseErr)
		}

		if applyErr := snap.Apply(&ev); applyErr != nil {
			if isTrailingLine(reader, readErr) {
				slog.Warn("ignoring invalid trailing session log event",
					slogs.Path, fileName,
					slogs.Index, lineNum,
					slogs.Error, applyErr,
				)
				needsHealEOF = true
				break
			}
			_ = f.Close()
			return nil, fmt.Errorf("fold session log %q line %d: %w", fileName, lineNum, applyErr)
		}

		events = append(events, ev)
		validOffset += int64(len(line))
		if errors.Is(readErr, io.EOF) {
			break
		}
	}

	if closeErr := f.Close(); closeErr != nil {
		return nil, fmt.Errorf("close session log %q: %w", fileName, closeErr)
	}

	if needsHealEOF {
		if truncErr := s.truncateFile(fileName, validOffset); truncErr != nil {
			return nil, truncErr
		}
	}

	if len(events) == 0 {
		return nil, nil
	}

	return &sessionState{
		snap:   snap,
		events: events,
	}, nil
}

func (s *Store) truncateFile(fileName string, size int64) error {
	f, err := s.root.OpenFile(fileName, os.O_RDWR, filePerm)
	if err != nil {
		return fmt.Errorf("open session log %q for truncate: %w", fileName, err)
	}
	if truncErr := f.Truncate(size); truncErr != nil {
		_ = f.Close()
		return fmt.Errorf("truncate session log %q: %w", fileName, truncErr)
	}
	if syncErr := f.Sync(); syncErr != nil {
		_ = f.Close()
		return fmt.Errorf("sync truncated session log %q: %w", fileName, syncErr)
	}

	return f.Close()
}

func decodeAndValidateEvent(raw []byte, expectedSessionID string) (Event, error) {
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return Event{}, err
	}
	if ev.Seq == 0 {
		return Event{}, errors.New("event seq must be positive")
	}
	if ev.SessionID == "" {
		ev.SessionID = expectedSessionID
	}
	if !ev.Kind.Valid() {
		return Event{}, fmt.Errorf("%w: %q", ErrUnknownEventKind, ev.Kind)
	}

	return ev, nil
}

func isTrailingLine(r *bufio.Reader, readErr error) bool {
	if errors.Is(readErr, io.EOF) {
		return true
	}
	rest, err := io.ReadAll(r)
	if err != nil {
		return false
	}

	return len(bytes.TrimSpace(rest)) == 0
}

func encodePayload(payload any) (json.RawMessage, error) {
	if payload == nil {
		return nil, nil
	}
	if raw, ok := payload.(json.RawMessage); ok {
		if len(raw) == 0 {
			return nil, nil
		}
		if !json.Valid(raw) {
			return nil, errors.New("invalid raw json payload")
		}

		return slices.Clone(raw), nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	return json.RawMessage(b), nil
}

func validateSessionID(id string) error {
	if id == "" || strings.HasPrefix(id, ".") {
		return fmt.Errorf("%w: %q", ErrInvalidSessionID, id)
	}
	for i := range len(id) {
		c := id[i]
		valid := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.'
		if !valid {
			return fmt.Errorf("%w: %q", ErrInvalidSessionID, id)
		}
	}

	return nil
}

func sessionFileName(sessionID string) string {
	return sessionID + fileExt
}

func cloneEventsSince(events []Event, sinceSeq uint64) []Event {
	var out []Event
	for i := range events {
		if events[i].Seq > sinceSeq {
			out = append(out, events[i].Clone())
		}
	}

	return out
}

// queueSub is an unbounded non-blocking FIFO queue bridging Store.Append to a
// subscriber's delivery goroutine so slow readers never block writers and
// bursty appends never drop events.
type queueSub[T any] struct {
	mu     sync.Mutex
	items  []T
	notify chan struct{}
	closed bool
}

func newQueueSub[T any](initial []T) *queueSub[T] {
	q := &queueSub[T]{
		items:  initial,
		notify: make(chan struct{}, 1),
	}
	if len(initial) > 0 {
		q.notify <- struct{}{}
	}

	return q
}

func (q *queueSub[T]) push(v T) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.items = append(q.items, v)
	q.mu.Unlock()

	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *queueSub[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()

	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *queueSub[T]) drain(ctx context.Context, storeDone <-chan struct{}, out chan<- T, onDone func()) {
	defer func() {
		q.close()
		onDone()
		close(out)
	}()

	for {
		q.mu.Lock()
		batch := q.items
		q.items = nil
		closed := q.closed
		q.mu.Unlock()

		for i := range batch {
			select {
			case <-ctx.Done():
				return
			case <-storeDone:
				return
			case out <- batch[i]:
			}
		}

		if closed {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-storeDone:
			return
		case <-q.notify:
		}
	}
}
