// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/server"
)

const (
	daemonPingTimeout  = 500 * time.Millisecond
	daemonStartTimeout = 5 * time.Second
	daemonPollInitial  = 25 * time.Millisecond
	daemonPollMax      = 250 * time.Millisecond
)

// DaemonOptions configures how ConnectOrSpawn attaches to or starts a scry
// daemon.
type DaemonOptions struct {
	SocketPath  string
	SessionsDir string
	IdleTimeout time.Duration
	Ephemeral   bool
	Workspace   string
	ReadOnly    bool
	Write       bool
}

// daemonSpawner is overridden in tests to observe or intercept daemon spawns.
var daemonSpawner = spawnDaemonProcess

// ConnectOrSpawn connects to a scry core server and returns a ready remote
// client along with a cleanup function.
//
// When opts.Ephemeral is true, an in-process server is started over bufconn
// and torn down when the returned cleanup function is called.
//
// Otherwise, ConnectOrSpawn tries to attach to an existing daemon at
// opts.SocketPath. If none is reachable, it spawns a detached `scry serve`
// process and polls with backoff until the UDS accepts connections. The
// returned cleanup closes only the client connection so the daemon stays warm.
func ConnectOrSpawn(ctx context.Context, opts DaemonOptions) (*remote.Client, func(), error) {
	if opts.IdleTimeout < 0 {
		return nil, nil, fmt.Errorf("daemon idle timeout must not be negative: %s", opts.IdleTimeout)
	}
	if opts.Ephemeral {
		return connectEphemeral(ctx, opts)
	}

	socketPath := opts.SocketPath
	if socketPath == "" {
		socketPath = defaultSocketPath()
	}
	opts.SocketPath = socketPath

	if client, err := tryConnectUnix(ctx, socketPath, opts.Workspace); err == nil {
		return client, func() { _ = client.Close() }, nil
	}

	if err := daemonSpawner(opts); err != nil {
		return nil, nil, fmt.Errorf("spawn scry daemon: %w", err)
	}

	client, err := waitForDaemon(ctx, socketPath, opts.Workspace, daemonStartTimeout)
	if err != nil {
		return nil, nil, err
	}

	return client, func() { _ = client.Close() }, nil
}

func connectEphemeral(ctx context.Context, opts DaemonOptions) (*remote.Client, func(), error) {
	rt, err := initServeRuntime(ctx, opts.ReadOnly, opts.Write)
	if err != nil {
		return nil, nil, err
	}

	srv, err := server.New(server.Options{
		SessionDir:       opts.SessionsDir,
		Fleet:            rt.fleet,
		BuiltinRunner:    rt.builtinRunner,
		EnvProvider:      rt.envProvider,
		InitialWorkspace: rt.initialWorkspace,
	})
	if err != nil {
		rt.cleanup()
		return nil, nil, fmt.Errorf("start ephemeral scry server: %w", err)
	}
	rt.bindServer(srv)

	lis, dialer := server.ListenBufconn(0)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = srv.Serve(lis)
	}()

	stopAll := func() {
		gracefulStop(srv)
		_ = lis.Close()
		<-serveDone
		rt.cleanup()
	}

	client, err := remote.DialBufconn(dialer)
	if err != nil {
		stopAll()
		return nil, nil, fmt.Errorf("dial ephemeral scry server: %w", err)
	}

	if err := pingDaemon(ctx, client, opts.Workspace); err != nil {
		_ = client.Close()
		stopAll()
		return nil, nil, fmt.Errorf("ping ephemeral scry server: %w", err)
	}

	cleanup := func() {
		_ = client.Close()
		stopAll()
	}

	return client, cleanup, nil
}

func tryConnectUnix(ctx context.Context, socketPath, workspaceID string) (*remote.Client, error) {
	client, err := remote.DialUnix(socketPath)
	if err != nil {
		return nil, err
	}
	if err := pingDaemon(ctx, client, workspaceID); err != nil {
		_ = client.Close()
		return nil, err
	}

	return client, nil
}

func pingDaemon(ctx context.Context, client *remote.Client, workspaceID string) error {
	pingCtx, cancel := context.WithTimeout(ctx, daemonPingTimeout)
	defer cancel()

	stream, err := client.Workspace().WatchWorkspace(pingCtx, &scryv1.WatchWorkspaceRequest{
		WorkspaceId: workspaceID,
	})
	if err != nil {
		return err
	}
	if _, err := stream.Recv(); err != nil {
		return err
	}

	return nil
}

func spawnDaemonProcess(opts DaemonOptions) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}

	args := buildServeArgs(opts)
	//nolint:noctx // detached daemon must outlive the caller's context.
	proc := exec.Command(exe, args...)
	proc.SysProcAttr = detachSysProcAttr()
	proc.Stdin = nil
	proc.Stdout = nil
	proc.Stderr = nil

	if err := proc.Start(); err != nil {
		return fmt.Errorf("start %q: %w", exe, err)
	}
	if proc.Process != nil {
		_ = proc.Process.Release()
	}

	return nil
}

func buildServeArgs(opts DaemonOptions) []string {
	args := []string{"serve", "--socket", opts.SocketPath}
	if opts.SessionsDir != "" {
		args = append(args, "--sessions-dir", opts.SessionsDir)
	}
	if opts.IdleTimeout >= 0 {
		args = append(args, "--idle-timeout", opts.IdleTimeout.String())
	}
	if opts.ReadOnly {
		args = append(args, "--readonly")
	}
	if opts.Write {
		args = append(args, "--write")
	}

	return args
}

func waitForDaemon(ctx context.Context, socketPath, workspaceID string, timeout time.Duration) (*remote.Client, error) {
	deadline := time.Now().Add(timeout)
	backoff := daemonPollInitial
	var lastErr error

	for {
		client, err := tryConnectUnix(ctx, socketPath, workspaceID)
		if err == nil {
			return client, nil
		}
		lastErr = err

		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, fmt.Errorf("timed out waiting for scry daemon at %q: %w", socketPath, lastErr)
		}

		sleep := min(backoff, remaining)
		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("wait for scry daemon at %q: %w", socketPath, ctx.Err())
		case <-timer.C:
		}

		backoff = min(backoff*2, daemonPollMax)
	}
}
