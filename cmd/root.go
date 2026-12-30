// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/fraser-isbester/scry/internal/agent/loop"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/color"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/config/data"
	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/fraser-isbester/scry/internal/view"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-colorable"
	"github.com/spf13/cobra"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/tools/clientcmd/api"
)

const (
	appName              = config.AppName
	shortAppDesc         = "A graphical CLI for your Kubernetes cluster management."
	longAppDesc          = "Scry is a CLI to view and manage your Kubernetes clusters."
	defaultWorkspaceName = "default"
	envScryEphemeral     = "SCRY_EPHEMERAL"
)

var _ data.KubeSettings = (*client.Config)(nil)

var (
	version, commit, date = "dev", "dev", client.NA
	scryFlags             *config.Flags
	daemonFlags           DaemonOptions
	k8sFlags              *genericclioptions.ConfigFlags

	rootCmd = &cobra.Command{
		Use:   appName,
		Short: shortAppDesc,
		Long:  longAppDesc,
		RunE:  run,
	}

	out = colorable.NewColorableStdout()
)

func setClientVersion(v string) {
	client.Version = v
}

func init() {
	setClientVersion(version)

	if err := config.InitLogLoc(); err != nil {
		fmt.Printf("Fail to init scry logs location %s\n", err)
	}

	rootCmd.AddCommand(versionCmd(), infoCmd(), devicesCmd())
	initScryFlags()
	initDaemonFlags()
	initK8sFlags()
	rootCmd.AddCommand(mcpCmd(), serveCmd()) // These take flags of the root.
}

// Execute root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func run(c *cobra.Command, _ []string) error {
	if err := config.InitLocs(); err != nil {
		return err
	}
	logFile, err := os.OpenFile(
		*scryFlags.LogFile,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		data.DefaultFileMod,
	)
	if err != nil {
		return fmt.Errorf("log file %q init failed: %w", *scryFlags.LogFile, err)
	}
	defer func() { _ = logFile.Close() }()
	defer func() {
		if err := recover(); err != nil {
			slog.Error("Boom!! scry init failed", slogs.Error, err)
			slog.Error("", slogs.Stack, string(debug.Stack()))
			printLogo(color.Red)
			fmt.Printf("%s", color.Colorize("Boom!! ", color.Red))
			fmt.Printf("%v.\n", err)
		}
	}()

	slog.SetDefault(slog.New(tint.NewTextHandler(logFile, &tint.Options{
		Level:      parseLevel(*scryFlags.LogLevel),
		TimeFormat: time.RFC3339,
	})))

	slog.Info("🐶 Scry starting up...")
	scryFlags.HeadlessSet = c.Flags().Changed("headless")
	scryFlags.SplashlessSet = c.Flags().Changed("splashless")
	cfg, err := loadConfiguration()
	if cfg == nil {
		// Fleet selection errors can't be recovered from.
		return err
	}
	if err != nil {
		// Only warn if there's an actual context configured
		if cfg.Scry.ActiveContextName() != "" {
			slog.Warn("Fail to load global/context configuration", slogs.Error, err)
		}
	}
	app := view.NewApp(cfg)
	app.SetAgentOpener(loop.Open)
	if app.Config.Scry.DefaultView != "" {
		app.Config.SetActiveView(app.Config.Scry.DefaultView)
	}

	if initErr := app.Init(version, int(*scryFlags.RefreshRate)); initErr != nil {
		return initErr
	}

	ctx := c.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	daemonOpts := resolveDaemonOptions(c, daemonFlags)
	remoteClient, cleanup, err := ConnectOrSpawn(ctx, daemonOpts)
	if err != nil {
		app.Halt()
		return err
	}
	defer cleanup()

	stopRemote := app.AttachRemote(remoteClient, daemonOpts.Workspace)
	defer stopRemote()

	if err := app.Run(); err != nil {
		return err
	}
	if view.ExitStatus != "" {
		return fmt.Errorf("view exit status %s", view.ExitStatus)
	}

	return nil
}

func loadConfiguration() (*config.Config, error) {
	k8sCfg := client.NewConfig(k8sFlags)
	scryCfg := config.NewConfig(k8sCfg)
	var errs error

	// Fleets live in the config file, so load it before dialing anything.
	if err := scryCfg.Load(config.AppConfigFile, false); err != nil {
		errs = errors.Join(errs, err)
	}
	sel, err := scryCfg.ResolveFleet(scryFlags, k8sFlags)
	if err != nil {
		return nil, fmt.Errorf("fleet selection failed: %w", err)
	}
	scryCfg.SetFleetSelection(sel)
	if sel.Current != "" {
		// Single cluster startup runs unchanged against the current context.
		k8sFlags.Context = &sel.Current
	}

	conn, err := client.InitConnection(k8sCfg, slog.Default())
	if err != nil {
		errs = errors.Join(errs, err)
	}
	scryCfg.SetConnection(conn)

	scryCfg.Scry.Override(scryFlags)
	if err := scryCfg.Refine(k8sFlags, scryFlags, k8sCfg); err != nil {
		slog.Error("Fail to refine scry config", slogs.Error, err)
		errs = errors.Join(errs, err)
	}

	// Try to access server version if that fail. Connectivity issue?
	// Skip connectivity checks if no context is configured
	if scryCfg.Scry.ActiveContextName() != "" {
		if !conn.CheckConnectivity() {
			ctx := scryCfg.Scry.ActiveContextName()
			errs = errors.Join(errs, fmt.Errorf("cannot connect to context: %s", ctx))
		}
		if !conn.ConnectionOK() {
			slog.Warn("💣 Kubernetes connectivity toast!")
			errs = errors.Join(errs, fmt.Errorf("k8s connection failed for context: %s", scryCfg.Scry.ActiveContextName()))
		} else {
			slog.Info("✅ Kubernetes connectivity OK")
		}
	} else {
		slog.Info("No context configured")
	}

	if err := scryCfg.Save(false); err != nil {
		slog.Error("Scry config save failed", slogs.Error, err)
		errs = errors.Join(errs, err)
	}

	return scryCfg, errs
}

func parseLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func initScryFlags() {
	scryFlags = config.NewFlags()
	rootCmd.Flags().Float32VarP(
		scryFlags.RefreshRate,
		"refresh", "r",
		config.DefaultRefreshRate,
		"Specify the default refresh rate as a float (sec)",
	)
	rootCmd.Flags().StringVarP(
		scryFlags.LogLevel,
		"logLevel", "l",
		config.DefaultLogLevel,
		"Specify a log level (error, warn, info, debug)",
	)
	rootCmd.Flags().StringVarP(
		scryFlags.LogFile,
		"logFile", "",
		config.AppLogFile,
		"Specify the log file",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Headless,
		"headless",
		config.DefaultHeadless,
		"Turn Scry header off (compact 1-row bridge bar)",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Logoless,
		"logoless",
		false,
		"Turn Scry logo off",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Crumbsless,
		"crumbsless",
		false,
		"Turn Scry crumbs off",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Splashless,
		"splashless",
		config.DefaultSplashless,
		"Turn Scry splash screen off",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Invert,
		"invert",
		false,
		"Invert skin (dark to light, light to dark), preserving colors",
	)
	rootCmd.Flags().BoolVarP(
		scryFlags.AllNamespaces,
		"all-namespaces", "A",
		false,
		"Launch Scry in all namespaces",
	)
	rootCmd.Flags().StringVarP(
		scryFlags.Command,
		"command", "c",
		config.DefaultCommand,
		"Overrides the default resource to load when the application launches",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.ReadOnly,
		"readonly",
		false,
		"Sets readOnly mode by overriding readOnly configuration setting",
	)
	rootCmd.Flags().BoolVar(
		scryFlags.Write,
		"write",
		false,
		"Sets write mode by overriding the readOnly configuration setting",
	)
	rootCmd.Flags().StringVar(
		scryFlags.ScreenDumpDir,
		"screen-dump-dir",
		"",
		"Sets a path to a dir for a screen dumps",
	)
	rootCmd.Flags().StringSliceVar(
		scryFlags.Contexts,
		"contexts",
		nil,
		"Comma separated kubeconfig contexts to connect to at once (repeatable)",
	)
	rootCmd.Flags().StringVar(
		scryFlags.Fleet,
		"fleet",
		"",
		"The name of a fleet of contexts defined in the Scry config",
	)
}

func initDaemonFlags() {
	daemonFlags = DaemonOptions{
		IdleTimeout: defaultIdleTimeout,
		Workspace:   defaultWorkspaceName,
	}
	rootCmd.Flags().BoolVar(
		&daemonFlags.Ephemeral,
		"ephemeral",
		false,
		"Run an in-process ephemeral daemon instead of attaching to a persistent background daemon",
	)
	rootCmd.Flags().StringVar(
		&daemonFlags.SocketPath,
		"socket",
		"",
		"Unix domain socket path for the scry daemon",
	)
	rootCmd.Flags().StringVar(
		&daemonFlags.SessionsDir,
		"sessions-dir",
		"",
		"Directory for durable agent session logs",
	)
	rootCmd.Flags().StringVar(
		&daemonFlags.Workspace,
		"workspace",
		defaultWorkspaceName,
		"Workspace ID to attach to on the scry daemon",
	)
	rootCmd.Flags().DurationVar(
		&daemonFlags.IdleTimeout,
		"idle-timeout",
		defaultIdleTimeout,
		"Idle timeout for a spawned scry daemon (0 disables)",
	)
}

func resolveDaemonOptions(c *cobra.Command, opts DaemonOptions) DaemonOptions {
	if strings.TrimSpace(opts.Workspace) == "" {
		opts.Workspace = defaultWorkspaceName
	}
	if !opts.Ephemeral && (c == nil || !c.Flags().Changed("ephemeral")) {
		if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(envScryEphemeral))); err == nil && v {
			opts.Ephemeral = true
		}
	}
	if scryFlags != nil {
		if !opts.ReadOnly && scryFlags.ReadOnly != nil && *scryFlags.ReadOnly {
			opts.ReadOnly = true
		}
		if !opts.Write && scryFlags.Write != nil && *scryFlags.Write {
			opts.Write = true
		}
	}

	return opts
}

func initK8sFlags() {
	k8sFlags = genericclioptions.NewConfigFlags(client.UsePersistentConfig)

	rootCmd.Flags().StringVar(
		k8sFlags.KubeConfig,
		"kubeconfig",
		"",
		"Path to the kubeconfig file to use for CLI requests",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.Timeout,
		"request-timeout",
		"",
		"The length of time to wait before giving up on a single server request",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.Context,
		"context",
		"",
		"The name of the kubeconfig context to use",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.ClusterName,
		"cluster",
		"",
		"The name of the kubeconfig cluster to use",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.AuthInfoName,
		"user",
		"",
		"The name of the kubeconfig user to use",
	)

	rootCmd.Flags().StringVarP(
		k8sFlags.Namespace,
		"namespace",
		"n",
		"",
		"If present, the namespace scope for this CLI request",
	)

	initAsFlags()
	initCertFlags()
	initK8sFlagCompletion()
}

func initAsFlags() {
	rootCmd.Flags().StringVar(
		k8sFlags.Impersonate,
		"as",
		"",
		"Username to impersonate for the operation",
	)

	rootCmd.Flags().StringArrayVar(
		k8sFlags.ImpersonateGroup,
		"as-group",
		[]string{},
		"Group to impersonate for the operation",
	)
}

func initCertFlags() {
	rootCmd.Flags().BoolVar(
		k8sFlags.Insecure,
		"insecure-skip-tls-verify",
		false,
		"If true, the server's caCertFile will not be checked for validity",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.CAFile,
		"certificate-authority",
		"",
		"Path to a cert file for the certificate authority",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.KeyFile,
		"client-key",
		"",
		"Path to a client key file for TLS",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.CertFile,
		"client-certificate",
		"",
		"Path to a client certificate file for TLS",
	)

	rootCmd.Flags().StringVar(
		k8sFlags.BearerToken,
		"token",
		"",
		"Bearer token for authentication to the API server",
	)
}

type (
	k8sPickerFn[T any] func(cfg *api.Config) map[string]T
	completeFn         func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)
)

func initK8sFlagCompletion() {
	_ = rootCmd.RegisterFlagCompletionFunc("context", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.Context {
		return cfg.Contexts
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("contexts", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.Context {
		return cfg.Contexts
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("fleet", func(_ *cobra.Command, _ []string, s string) ([]string, cobra.ShellCompDirective) {
		names := make(map[string]struct{})
		for _, n := range config.FleetNames(config.AppConfigFile) {
			names[n] = struct{}{}
		}

		return filterFlagCompletions(names, s)
	})

	_ = rootCmd.RegisterFlagCompletionFunc("cluster", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.Cluster {
		return cfg.Clusters
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("user", k8sFlagCompletion(func(cfg *api.Config) map[string]*api.AuthInfo {
		return cfg.AuthInfos
	}))

	_ = rootCmd.RegisterFlagCompletionFunc("namespace", func(_ *cobra.Command, _ []string, s string) ([]string, cobra.ShellCompDirective) {
		conn := client.NewConfig(k8sFlags)
		if c, err := client.InitConnection(conn, slog.Default()); err == nil {
			if nss, err := c.ValidNamespaceNames(); err == nil {
				return filterFlagCompletions(nss, s)
			}
		}

		return nil, cobra.ShellCompDirectiveError
	})
}

func k8sFlagCompletion[T any](picker k8sPickerFn[T]) completeFn {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		conn := client.NewConfig(k8sFlags)
		cfg, err := conn.RawConfig()
		if err != nil {
			slog.Error("K8s raw config getter failed", slogs.Error, err)
		}

		return filterFlagCompletions(picker(&cfg), toComplete)
	}
}

func filterFlagCompletions[T any](m map[string]T, s string) ([]string, cobra.ShellCompDirective) {
	cc := make([]string, 0, len(m))
	for name := range m {
		if strings.HasPrefix(name, s) {
			cc = append(cc, name)
		}
	}

	return cc, cobra.ShellCompDirectiveNoFileComp
}
