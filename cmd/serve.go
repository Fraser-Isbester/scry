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

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/fraser-isbester/scry/internal/workspace"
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

	phoneAddr string
	phoneCert string
	phoneKey  string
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

// loadServeConfig reads the config, with the fleet that the flags select.
func loadServeConfig(readOnly, write bool) (k8sCfg *client.Config, scryCfg *config.Config, err error) {
	kf := k8sFlags
	if kf == nil {
		kf = genericclioptions.NewConfigFlags(false)
	}
	bf := config.NewFlags()
	if scryFlags != nil {
		*bf = *scryFlags
	}
	if readOnly {
		v := true
		bf.ReadOnly = &v
	}
	if write {
		v := true
		bf.Write = &v
	}

	k8sCfg = client.NewConfig(kf)
	scryCfg = config.NewConfig(k8sCfg)
	if err := scryCfg.Load(config.AppConfigFile, false); err != nil {
		slog.Warn("Scry serve config load skipped or partial", slogs.Error, err)
	}
	scryCfg.Scry.Override(bf)
	selected, err := scryCfg.ResolveFleet(bf, kf)
	if err != nil {
		// Without it the daemon would run, and show clients an empty fleet.
		return nil, nil, fmt.Errorf("fleet selection failed: %w", err)
	}
	scryCfg.SetFleetSelection(selected)

	return k8sCfg, scryCfg, nil
}

func initServeRuntime(ctx context.Context, readOnly, write bool) (*serveRuntime, error) {
	rt := &serveRuntime{
		bindServer: func(*server.Server) {},
		cleanup:    func() {},
	}

	k8sCfg, scryCfg, err := loadServeConfig(readOnly, write)
	if err != nil {
		return nil, err
	}

	sel := scryCfg.FleetSelection()
	// Always construct fleet.Fleet even when 0 contexts are configured at startup
	// so FleetService.SetFleet / WorkspaceService.Dispatch(SetFleet) can dial clusters later.
	fl := fleet.New(k8sCfg, fleet.Options{
		ProxyFor:  scryCfg.Scry.ContextProxy,
		FailAfter: int(scryCfg.Scry.MaxConnRetry),
		OnReady:   func(s *fleet.Session) { s.Activate(scryCfg.ActiveNamespace()) },
	})
	fleetCtx, cancelFleet := context.WithCancel(ctx)
	if len(sel.Contexts) > 0 {
		contexts := slices.Clone(sel.Contexts)
		go func() {
			if err := fl.Dial(fleetCtx, contexts...); err != nil && !errors.Is(err, context.Canceled) {
				slog.Debug("Scry serve background fleet dial failed", slogs.Error, err)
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

	agentCfg := scryCfg.Scry.AgentConfig()
	var agentErr error
	if agentCfg != nil {
		// Loading does not validate, and it is validation that sets the audit log.
		agentErr = agentCfg.Validate()
	}

	initialPrimary := sel.Current
	if initialPrimary == "" && len(sel.Contexts) > 0 {
		initialPrimary = sel.Contexts[0]
	}
	initialNS := scryCfg.ActiveNamespace()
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

	rt.envProvider = serveEnv(scryCfg, sel.Contexts, fl, &srvRef)

	rt.fleet = fl
	rt.builtinRunner = server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Config:       agentCfg,
		ConfigErr:    agentErr,
		Fleet:        agentFleet,
		FleetManager: fl,
		ReadOnly:     scryCfg.IsReadOnlyFor,
		Aliases:      func() map[string]string { return scryCfg.FleetSelection().Aliases },
		RootNS:       scryCfg.Scry.IstioRootNamespace(),
		Source:       "daemon",
	})
	rt.bindServer = func(s *server.Server) {
		srvRef.Store(s)
	}
	rt.cleanup = func() {
		cancelFleet()
		fl.Close()
	}

	return rt, nil
}

// serveEnv tells what the workspaces may do: which contexts are read-only, and
// which can be reached.
func serveEnv(cfg *config.Config, contexts []string, fl *fleet.Fleet, srvRef *atomic.Pointer[server.Server]) func() workspace.Env {
	return func() workspace.Env {
		ro := make(map[string]bool)
		markRO := func(ctxName string) {
			if ctxName != "" && cfg.IsReadOnlyFor(ctxName) {
				ro[ctxName] = true
			}
		}
		for _, c := range contexts {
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
}

func defaultSocketPath() string {
	return server.DefaultSocketPath()
}

func serveCmd() *cobra.Command {
	var f serveFlags
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the scry background daemon over a Unix domain socket",
		Long: "Run the scry core gRPC daemon over a local Unix domain socket.\n\n" +
			"Clients attach to the daemon to share warm caches, workspace state, and\n" +
			"durable agent sessions across TUI restarts. The daemon exits cleanly once\n" +
			"it has been idle for --idle-timeout (or stays up when set to 0).\n\n" +
			"With --phone-addr it also serves phones paired with `scry devices pair`, and\n" +
			"stays up unless --idle-timeout is given.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.phoneAddr != "" && !cmd.Flags().Changed("idle-timeout") {
				f.idleTimeout = 0
			}
			return runServe(cmd.Context(), &f)
		},
	}

	cmd.Flags().StringVar(&f.socketPath, "socket", defaultSocketPath(),
		"Unix domain socket path for the scry daemon")
	cmd.Flags().StringVar(&f.sessionsDir, "sessions-dir", sessionlog.DefaultDir(),
		"Directory for durable agent session logs")
	cmd.Flags().DurationVar(&f.idleTimeout, "idle-timeout", defaultIdleTimeout,
		"Shut down after this much idle time with no active streams, RPCs, or turns (0 disables)")
	cmd.Flags().BoolVar(&f.readOnly, "readonly", false,
		"Sets readOnly mode by overriding readOnly configuration setting")
	cmd.Flags().BoolVar(&f.write, "write", false,
		"Sets write mode by overriding the readOnly configuration setting")
	for _, name := range []string{"kubeconfig", "context", "contexts", "fleet"} {
		if fl := rootCmd.Flags().Lookup(name); fl != nil {
			cmd.Flags().AddFlag(fl)
		}
	}
	cmd.Flags().StringVar(&f.phoneAddr, "phone-addr", "",
		"Serve paired phones over HTTP on this address, such as 127.0.0.1:7433. Other than loopback needs TLS")
	cmd.Flags().StringVar(&f.phoneCert, "phone-tls-cert", "", "TLS certificate file for --phone-addr")
	cmd.Flags().StringVar(&f.phoneKey, "phone-tls-key", "", "TLS private key file for --phone-addr")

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

	// Without its locations the config file is never found, and with it goes
	// every readOnly it sets.
	err = config.InitLocs()
	if err != nil {
		return err
	}
	rt, err := initServeRuntime(ctx, f.readOnly, f.write)
	if err != nil {
		return err
	}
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
		return fmt.Errorf("create scry server: %w", err)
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

	stopPhones, phoneErr, err := servePhones(ctx, srv, f)
	if err != nil {
		return err
	}
	defer stopPhones()

	slog.Info("Scry daemon listening",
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
			return fmt.Errorf("serve scry daemon: %w", err)
		}
		return nil
	case err := <-phoneErr:
		gracefulStop(srv)
		<-serveErr
		return fmt.Errorf("serve phones on %q: %w", f.phoneAddr, err)
	case <-sigCtx.Done():
		slog.Info("Scry daemon shutting down on signal")
		stopPhones() // Its streams would hold up a graceful stop.
		gracefulStop(srv)
		<-serveErr
		return nil
	case <-srv.IdleNotify():
		slog.Info("Scry daemon shutting down after idle timeout", slogs.Duration, f.idleTimeout)
		stopPhones()
		gracefulStop(srv)
		<-serveErr
		return nil
	}
}

func gracefulStop(srv *server.Server) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.GracefulStop()
	}()

	timer := time.NewTimer(serveShutdownTimeout)
	defer timer.Stop()

	select {
	case <-done:
	case <-timer.C:
		srv.Stop()
		<-done
	}
}
