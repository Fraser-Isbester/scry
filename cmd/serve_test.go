// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServeCmdFlagsAndDefaultSocketPath(t *testing.T) {
	c := serveCmd()
	assert.Equal(t, "serve", c.Use)
	assert.NotNil(t, c.Flags().Lookup("socket"))
	assert.NotNil(t, c.Flags().Lookup("sessions-dir"))

	idleFlag := c.Flags().Lookup("idle-timeout")
	require.NotNil(t, idleFlag)
	assert.Equal(t, defaultIdleTimeout.String(), idleFlag.DefValue)

	t.Run("XDG_RUNTIME_DIR set", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", "/run/user/4242")
		assert.Equal(t, filepath.FromSlash("/run/user/4242/scry/scry.sock"), defaultSocketPath())
	})

	t.Run("XDG_RUNTIME_DIR empty falls back to temp dir", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", "")
		got := defaultSocketPath()
		assert.Equal(t, "scry.sock", filepath.Base(got))
		assert.Contains(t, got, "scry-")
	})
}

func TestConnectOrSpawnEphemeral(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, cleanup, err := ConnectOrSpawn(ctx, DaemonOptions{
		Ephemeral: true,
		Workspace: "ephemeral-ws",
	})
	require.NoError(t, err)
	require.NotNil(t, client)
	require.NotNil(t, cleanup)

	dispResp, err := client.Workspace().Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ephemeral-ws",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetNamespace{
				SetNamespace: &scryv1.SetNamespaceCommand{Namespace: "payments"},
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, dispResp.GetState())
	require.NotEmpty(t, dispResp.GetState().GetStack())
	topTable := dispResp.GetState().GetStack()[len(dispResp.GetState().GetStack())-1].GetTable()
	require.NotNil(t, topTable)
	assert.Equal(t, "payments", topTable.GetNamespace())

	sessResp, err := client.Agent().CreateSession(ctx, &scryv1.CreateSessionRequest{
		WorkspaceId: "ephemeral-ws",
		Title:       "triage crashloop",
		Mode:        scryv1.AgentMode_AGENT_MODE_SAFETY,
	})
	require.NoError(t, err)
	require.NotNil(t, sessResp.GetSession())
	assert.NotEmpty(t, sessResp.GetSession().GetSessionId())
	assert.Equal(t, "triage crashloop", sessResp.GetSession().GetTitle())

	cleanup()

	// After cleanup, the in-process server and client are shut down.
	postCtx, postCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer postCancel()
	_, err = client.Agent().CreateSession(postCtx, &scryv1.CreateSessionRequest{Title: "after-close"})
	assert.Error(t, err)
}

func TestRunServeUDSLifecycleAndIdleTimeout(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "scry.sock")
	sessionsDir := filepath.Join(dir, "sessions")

	// Guard against accidental spawn when attaching to an already-running daemon.
	var spawnCalls atomic.Int32
	origSpawner := daemonSpawner
	daemonSpawner = func(DaemonOptions) error {
		spawnCalls.Add(1)
		return nil
	}
	t.Cleanup(func() { daemonSpawner = origSpawner })

	serveCtx, serveCancel := context.WithCancel(context.Background())
	defer serveCancel()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- runServe(serveCtx, &serveFlags{
			socketPath:  sock,
			sessionsDir: sessionsDir,
			idleTimeout: 200 * time.Millisecond,
		})
	}()

	// Wait for the UDS socket file to appear before attaching.
	require.Eventually(t, func() bool {
		_, statErr := os.Stat(sock)
		return statErr == nil
	}, 3*time.Second, 10*time.Millisecond, "daemon socket did not appear")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Client 1 attaches to the running daemon without spawning a new process.
	c1, cleanup1, err := ConnectOrSpawn(ctx, DaemonOptions{
		SocketPath:  sock,
		SessionsDir: sessionsDir,
		Workspace:   "ops",
	})
	require.NoError(t, err)
	assert.Zero(t, spawnCalls.Load(), "ConnectOrSpawn should attach to running daemon without spawning")

	_, err = c1.Workspace().Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ops",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetNamespace{
				SetNamespace: &scryv1.SetNamespaceCommand{Namespace: "prod"},
			},
		},
	})
	require.NoError(t, err)

	_, err = c1.Workspace().Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ops",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFilter{
				SetFilter: &scryv1.SetFilterCommand{Filter: "checkout"},
			},
		},
	})
	require.NoError(t, err)

	// Disconnect client 1; daemon remains alive and retains workspace state.
	cleanup1()

	// Client 2 reconnects and observes persisted workspace state.
	c2, cleanup2, err := ConnectOrSpawn(ctx, DaemonOptions{
		SocketPath:  sock,
		SessionsDir: sessionsDir,
		Workspace:   "ops",
	})
	require.NoError(t, err)
	assert.Zero(t, spawnCalls.Load(), "reconnect should attach without spawning")

	watchCtx, watchCancel := context.WithTimeout(ctx, 2*time.Second)
	stream, err := c2.Workspace().WatchWorkspace(watchCtx, &scryv1.WatchWorkspaceRequest{
		WorkspaceId: "ops",
	})
	require.NoError(t, err)

	ev, err := stream.Recv()
	require.NoError(t, err)
	watchCancel()

	require.NotNil(t, ev.GetState())
	require.NotEmpty(t, ev.GetState().GetStack())
	topTable := ev.GetState().GetStack()[len(ev.GetState().GetStack())-1].GetTable()
	require.NotNil(t, topTable)
	assert.Equal(t, "prod", topTable.GetNamespace())
	assert.Equal(t, "checkout", topTable.GetFilter())

	// Disconnect client 2 so the daemon becomes idle.
	cleanup2()

	// Daemon should shut down automatically after its idle timeout elapses.
	select {
	case err := <-serveErr:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		serveCancel()
		t.Fatal("daemon did not shut down automatically after idle timeout")
	}
}

func TestConnectOrSpawnTriggersSpawnAndWaits(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "spawn.sock")
	sessionsDir := filepath.Join(dir, "sessions")

	serveCtx, serveCancel := context.WithCancel(context.Background())
	defer serveCancel()

	serveErr := make(chan error, 1)
	var spawnCalls atomic.Int32

	origSpawner := daemonSpawner
	daemonSpawner = func(opts DaemonOptions) error {
		spawnCalls.Add(1)
		go func() {
			// Delay slightly to exercise ConnectOrSpawn's backoff polling loop.
			time.Sleep(40 * time.Millisecond)
			serveErr <- runServe(serveCtx, &serveFlags{
				socketPath:  opts.SocketPath,
				sessionsDir: opts.SessionsDir,
				idleTimeout: opts.IdleTimeout,
			})
		}()
		return nil
	}
	t.Cleanup(func() { daemonSpawner = origSpawner })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, cleanup, err := ConnectOrSpawn(ctx, DaemonOptions{
		SocketPath:  sock,
		SessionsDir: sessionsDir,
		IdleTimeout: 150 * time.Millisecond,
		Workspace:   "spawned",
	})
	require.NoError(t, err)
	assert.Equal(t, int32(1), spawnCalls.Load())

	resp, err := client.Agent().CreateSession(ctx, &scryv1.CreateSessionRequest{
		WorkspaceId: "spawned",
		Title:       "spawn-check",
	})
	require.NoError(t, err)
	assert.Equal(t, "spawn-check", resp.GetSession().GetTitle())

	cleanup()

	select {
	case err := <-serveErr:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		serveCancel()
		t.Fatal("spawned daemon did not exit on idle timeout")
	}
}

func TestBuildServeArgsForwardsZeroIdleTimeoutAndReadOnly(t *testing.T) {
	args := buildServeArgs(DaemonOptions{
		SocketPath:  "/tmp/scry.sock",
		SessionsDir: "/tmp/sessions",
		IdleTimeout: 0,
		ReadOnly:    true,
	})
	assert.Equal(t, []string{
		"serve",
		"--socket", "/tmp/scry.sock",
		"--sessions-dir", "/tmp/sessions",
		"--idle-timeout", "0s",
		"--readonly",
	}, args)

	writeArgs := buildServeArgs(DaemonOptions{
		SocketPath:  "/tmp/scry.sock",
		IdleTimeout: 5 * time.Minute,
		Write:       true,
	})
	assert.Equal(t, []string{
		"serve",
		"--socket", "/tmp/scry.sock",
		"--idle-timeout", "5m0s",
		"--write",
	}, writeArgs)
}

func TestInitServeRuntimeAlwaysCreatesFleetAndReadOnlyEnv(t *testing.T) {
	c := serveCmd()
	assert.NotNil(t, c.Flags().Lookup("readonly"))
	assert.NotNil(t, c.Flags().Lookup("write"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rt, err := initServeRuntime(ctx, true, false)
	require.NoError(t, err)
	defer rt.cleanup()

	assert.NotNil(t, rt.fleet, "fleet.Fleet must always be constructed even with 0 contexts")
	assert.NotNil(t, rt.builtinRunner)
	assert.NotNil(t, rt.envProvider)
	assert.NotNil(t, rt.initialWorkspace)
}
