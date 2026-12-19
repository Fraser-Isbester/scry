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
	"slices"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/server"
	"github.com/fraser-isbester/bosun/internal/sessionlog"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

const (
	defaultIdleTimeout   = 15 * time.Minute
	serveShutdownTimeout = 5 * time.Second
)

type serveFlags struct {
	socketPath  string
	sessionsDir string
	idleTimeout time.Duration
	readOnly    bool
	write       bool
}

type serveRuntime struct {
	fleet            *fleet.Fleet
	builtinRunner    server.Runner
	envProvider      func() workspace.Env
	initialWorkspace *workspace.State
	bindServer       func(*server.Server)
	cleanup          func()
}

var _ agent.Fleet = dynamicFleet{}

// dynamicFleet implements agent.Fleet by reading the server's active primary
// cluster dynamically rather than freezing it to the startup context.
type dynamicFleet struct {
	*fleet.Fleet
	primary func() string
}

func (f dynamicFleet) Current() *fleet.Session {
	p := f.primary()
	if p == "" {
		return nil
	}
	s, _ := f.Get(fleet.ClusterName(p))

	return s
}

func initServeRuntime(ctx context.Context, readOnly, write bool) *serveRuntime {
	rt := &serveRuntime{
		bindServer: func(*server.Server) {},
		cleanup:    func() {},
	}

	kf := k8sFlags
	if kf == nil {
		kf = genericclioptions.NewConfigFlags(false)
	}
	bf := config.NewFlags()
	if bosunFlags != nil {
		*bf = *bosunFlags
	}
	if readOnly {
		v := true
		bf.ReadOnly = &v
	}
	if write {
		v := true
		bf.Write = &v
	}

	k8sCfg := client.NewConfig(kf)
	bosunCfg := config.NewConfig(k8sCfg)
	if err := bosunCfg.Load(config.AppConfigFile, false); err != nil {
		slog.Debug("Bosun serve config load skipped or partial", slogs.Error, err)
	}
	bosunCfg.Bosun.Override(bf)
	if sel, err := bosunCfg.ResolveFleet(bf, kf); err == nil {
		bosunCfg.SetFleetSelection(sel)
	} else {
		slog.Debug("Bosun serve fleet resolution skipped", slogs.Error, err)
	}

	sel := bosunCfg.FleetSelection()
	// Always construct fleet.Fleet even when 0 contexts are configured at startup
	// so FleetService.SetFleet / WorkspaceService.Dispatch(SetFleet) can dial clusters later.
	fl := fleet.New(k8sCfg, fleet.Options{
		ProxyFor:  bosunCfg.Bosun.ContextProxy,
		FailAfter: int(bosunCfg.Bosun.MaxConnRetry),
		OnReady:   func(s *fleet.Session) { s.Activate(bosunCfg.ActiveNamespace()) },
	})
	fleetCtx, cancelFleet := context.WithCancel(ctx)
	if len(sel.Contexts) > 0 {
		contexts := slices.Clone(sel.Contexts)
		go func() {
			if err := fl.Dial(fleetCtx, contexts...); err != nil && !errors.Is(err, context.Canceled) {
				slog.Debug("Bosun serve background fleet dial failed", slogs.Error, err)
			}
		}()
	}
	go watchFleet(fleetCtx, fl)

	var srvRef atomic.Pointer[server.Server]
	primaryFn := func() string {
		if s := srvRef.Load(); s != nil {
			if p := s.FleetSelection().Primary; p != "" {
				return p
			}
		}
		if sel.Current != "" {
			return sel.Current
		}
		if len(sel.Contexts) > 0 {
			return sel.Contexts[0]
		}
		return ""
	}
	agentFleet := dynamicFleet{Fleet: fl, primary: primaryFn}

	var (
		agentCfg *config.Agent
		agentErr = bosunCfg.Bosun.AgentError()
	)
	if agentErr == nil {
		agentCfg = bosunCfg.Bosun.AgentConfig()
	}

	initialPrimary := sel.Current
	if initialPrimary == "" && len(sel.Contexts) > 0 {
		initialPrimary = sel.Contexts[0]
	}
	initialNS := bosunCfg.ActiveNamespace()
	if initialNS == "" {
		initialNS = client.DefaultNamespace
	}
	rt.initialWorkspace = &workspace.State{
		Fleet: workspace.FleetSelection{
			Contexts: slices.Clone(sel.Contexts),
			Primary:  initialPrimary,
		},
		Stack: []workspace.ViewState{
			workspace.TableView{
				GVR:       *client.NewGVR("v1/pods"),
				Namespace: initialNS,
			},
		},
		Drawer: workspace.DrawerClosed,
	}

	rt.envProvider = func() workspace.Env {
		ro := make(map[string]bool)
		markRO := func(ctxName string) {
			if ctxName != "" && bosunCfg.IsReadOnlyFor(ctxName) {
				ro[ctxName] = true
			}
		}
		for _, c := range sel.Contexts {
			markRO(c)
		}
		if s := srvRef.Load(); s != nil {
			for _, c := range s.FleetSelection().Contexts {
				markRO(c)
			}
		}

		env := workspace.Env{
			ReadOnlyContexts: ro,
		}
		sessions := fl.Sessions()
		if len(sessions) > 0 {
			reachable := make(map[string]bool, len(sessions))
			for _, sess := range sessions {
				ctxName := sess.Context()
				markRO(ctxName)
				h := sess.Health()
				reachable[ctxName] = h == fleet.Live || h == fleet.Syncing || h == fleet.Stale
			}
			env.ReachableContexts = reachable
		}

		return env
	}

	rt.fleet = fl
	rt.builtinRunner = server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Config:       agentCfg,
		ConfigErr:    agentErr,
		Fleet:        agentFleet,
		FleetManager: fl,
		ReadOnly:     bosunCfg.IsReadOnlyFor,
		Aliases:      func() map[string]string { return bosunCfg.FleetSelection().Aliases },
		RootNS:       bosunCfg.Bosun.IstioRootNamespace(),
		Source:       "daemon",
	})
	rt.bindServer = func(s *server.Server) {
		srvRef.Store(s)
	}
	rt.cleanup = func() {
		cancelFleet()
		fl.Close()
	}

	return rt
}

func defaultSocketPath() string {
	return server.DefaultSocketPath()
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
	cmd.Flags().BoolVar(&f.readOnly, "readonly", false,
		"Sets readOnly mode by overriding readOnly configuration setting")
	cmd.Flags().BoolVar(&f.write, "write", false,
		"Sets write mode by overriding the readOnly configuration setting")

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

	rt := initServeRuntime(ctx, f.readOnly, f.write)
	defer rt.cleanup()

	srv, err := server.New(server.Options{
		Sessions:         store,
		Fleet:            rt.fleet,
		BuiltinRunner:    rt.builtinRunner,
		EnvProvider:      rt.envProvider,
		InitialWorkspace: rt.initialWorkspace,
		IdleTimeout:      f.idleTimeout,
	})
	if err != nil {
		return fmt.Errorf("create bosun server: %w", err)
	}
	rt.bindServer(srv)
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
