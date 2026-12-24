// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

const (
	socketDirPerm      = 0o700
	socketFilePerm     = 0o600
	staleProbeTimeout  = 200 * time.Millisecond
	defaultBufconnSize = 1024 * 1024
)

// ErrSocketInUse is returned by ListenUDS when an active daemon is already
// accepting connections on the target socket path.
var ErrSocketInUse = errors.New("unix socket is already in use by another process")

// DefaultSocketPath returns the default UDS path for the scry daemon under
// $XDG_RUNTIME_DIR/scry/scry.sock, falling back to a per-UID temp directory.
func DefaultSocketPath() string {
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		return filepath.Join(runtimeDir, "scry", "scry.sock")
	}

	return filepath.Join(os.TempDir(), "scry-"+strconv.Itoa(os.Geteuid()), "scry.sock")
}

// ListenUDS creates a Unix domain socket listener at path with 0700 parent
// directory permissions, 0600 socket permissions, stale socket cleanup, and
// same-UID peer credential verification where supported by the OS.
func ListenUDS(path string) (net.Listener, error) {
	if path == "" {
		return nil, errors.New("unix socket path must not be empty")
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, socketDirPerm); err != nil {
		return nil, fmt.Errorf("create socket directory %q: %w", dir, err)
	}
	if err := os.Chmod(dir, socketDirPerm); err != nil {
		return nil, fmt.Errorf("chmod socket directory %q: %w", dir, err)
	}

	if err := cleanStaleSocket(path); err != nil {
		return nil, err
	}

	var lc net.ListenConfig
	lis, err := lc.Listen(context.Background(), "unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen unix %q: %w", path, err)
	}

	if err := os.Chmod(path, socketFilePerm); err != nil {
		_ = lis.Close()
		return nil, fmt.Errorf("chmod unix socket %q: %w", path, err)
	}

	return &peerCredListener{Listener: lis}, nil
}

func cleanStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat existing socket %q: %w", path, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("path %q exists and is not a unix socket", path)
	}

	d := net.Dialer{Timeout: staleProbeTimeout}
	conn, dialErr := d.DialContext(context.Background(), "unix", path)
	if dialErr == nil {
		_ = conn.Close()
		return fmt.Errorf("%w: %s", ErrSocketInUse, path)
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket %q: %w", path, err)
	}

	return nil
}

type peerCredListener struct {
	net.Listener
}

func (l *peerCredListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if err := verifyPeerUID(conn); err != nil {
			_ = conn.Close()
			continue
		}
		return conn, nil
	}
}

// ListenBufconn creates an in-memory gRPC listener and matching context dialer
// for tests and --ephemeral single-process mode.
func ListenBufconn(bufSize int) (lis *bufconn.Listener, dialer func(context.Context, string) (net.Conn, error)) {
	if bufSize <= 0 {
		bufSize = defaultBufconnSize
	}
	lis = bufconn.Listen(bufSize)
	dialer = func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}

	return lis, dialer
}

// DialUDS creates a gRPC ClientConn connected to a local Unix domain socket.
func DialUDS(path string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	allOpts := make([]grpc.DialOption, 0, len(opts)+1)
	allOpts = append(allOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	allOpts = append(allOpts, opts...)

	return grpc.NewClient("unix://"+path, allOpts...)
}
