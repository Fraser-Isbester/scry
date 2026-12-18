// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fraser-isbester/bosun/internal/server"
	"github.com/fraser-isbester/bosun/internal/sessionlog"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
)

const (
	defaultIdleTimeout   = 15 * time.Minute
	serveShutdownTimeout = 5 * time.Second
)

type serveFlags struct {
	socketPath  string
	sessionsDir string
	idleTimeout time.Duration
}

func defaultSocketPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "bosun", "bosun.sock")
	}

	return filepath.Join(os.TempDir(), fmt.Sprintf("bosun-%d", os.Getuid()), "bosun.sock")
}

func serveCmd() *cobra.Command {
	var f serveFlags
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the bosun background daemon over a Unix domain socket",
		Long: "Run the bosun core gRPC daemon over a local Unix domain socket.\n\n" +
			"Clients attach to the daemon to share warm caches, workspace state, and\n" +
			"durable agent sessions across TUI restarts. The daemon exits cleanly once\n" +
			"it has been idle for --idle-timeout (or stays up when set to 0).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServe(cmd.Context(), &f)
		},
	}

	cmd.Flags().StringVar(&f.socketPath, "socket", defaultSocketPath(),
		"Unix domain socket path for the bosun daemon")
	cmd.Flags().StringVar(&f.sessionsDir, "sessions-dir", sessionlog.DefaultDir(),
		"Directory for durable agent session logs")
	cmd.Flags().DurationVar(&f.idleTimeout, "idle-timeout", defaultIdleTimeout,
		"Shut down after this much idle time with no active streams, RPCs, or turns (0 disables)")

	return cmd
}

func runServe(ctx context.Context, f *serveFlags) error {
	if f == nil {
		f = &serveFlags{}
	}
	socketPath := f.socketPath
	if socketPath == "" {
		socketPath = defaultSocketPath()
	}
	sessionsDir := f.sessionsDir
	if sessionsDir == "" {
		sessionsDir = sessionlog.DefaultDir()
	}
	if f.idleTimeout < 0 {
		return fmt.Errorf("--idle-timeout must not be negative: %s", f.idleTimeout)
	}

	store, err := sessionlog.NewStore(sessionsDir)
	if err != nil {
		return fmt.Errorf("open session store %q: %w", sessionsDir, err)
	}
	defer func() { _ = store.Close() }()

	srv, err := server.New(server.Options{
		Sessions:    store,
		IdleTimeout: f.idleTimeout,
	})
	if err != nil {
		return fmt.Errorf("create bosun server: %w", err)
	}
	defer func() { _ = srv.Close() }()

	lis, err := server.ListenUDS(socketPath)
	if err != nil {
		return fmt.Errorf("listen on %q: %w", socketPath, err)
	}
	defer func() { _ = lis.Close() }()

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.Info("Bosun daemon listening",
		slogs.Path, socketPath,
		slogs.Dir, sessionsDir,
		slogs.Duration, f.idleTimeout,
	)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(lis)
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("serve bosun daemon: %w", err)
		}
		return nil
	case <-sigCtx.Done():
		slog.Info("Bosun daemon shutting down on signal")
		gracefulStopWithTimeout(srv, serveShutdownTimeout)
		<-serveErr
		return nil
	case <-srv.IdleNotify():
		slog.Info("Bosun daemon shutting down after idle timeout", slogs.Duration, f.idleTimeout)
		gracefulStopWithTimeout(srv, serveShutdownTimeout)
		<-serveErr
		return nil
	}
}

func gracefulStopWithTimeout(srv *server.Server, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.GracefulStop()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
	case <-timer.C:
		srv.Stop()
		<-done
	}
}
