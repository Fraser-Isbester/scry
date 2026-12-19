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

	"github.com/fraser-isbester/bosun/internal/agent/loop"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/color"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"github.com/fraser-isbester/bosun/internal/view"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-colorable"
	"github.com/spf13/cobra"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/tools/clientcmd/api"
)

const (
	appName              = config.AppName
	shortAppDesc         = "A graphical CLI for your Kubernetes cluster management."
	longAppDesc          = "Bosun is a CLI to view and manage your Kubernetes clusters."
	defaultWorkspaceName = "default"
	envBosunEphemeral    = "BOSUN_EPHEMERAL"
)

var _ data.KubeSettings = (*client.Config)(nil)

var (
	version, commit, date = "dev", "dev", client.NA
	bosunFlags            *config.Flags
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
		fmt.Printf("Fail to init bosun logs location %s\n", err)
	}

	rootCmd.AddCommand(versionCmd(), infoCmd(), serveCmd())
	initBosunFlags()
	initDaemonFlags()
	initK8sFlags()
	rootCmd.AddCommand(mcpCmd())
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
		*bosunFlags.LogFile,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		data.DefaultFileMod,
	)
	if err != nil {
		return fmt.Errorf("log file %q init failed: %w", *bosunFlags.LogFile, err)
	}
	defer func() { _ = logFile.Close() }()
	defer func() {
		if err := recover(); err != nil {
			slog.Error("Boom!! bosun init failed", slogs.Error, err)
			slog.Error("", slogs.Stack, string(debug.Stack()))
			printLogo(color.Red)
			fmt.Printf("%s", color.Colorize("Boom!! ", color.Red))
			fmt.Printf("%v.\n", err)
		}
	}()

	slog.SetDefault(slog.New(tint.NewTextHandler(logFile, &tint.Options{
		Level:      parseLevel(*bosunFlags.LogLevel),
		TimeFormat: time.RFC3339,
	})))

	slog.Info("🐶 Bosun starting up...")
	bosunFlags.HeadlessSet = c.Flags().Changed("headless")
	bosunFlags.SplashlessSet = c.Flags().Changed("splashless")
	cfg, err := loadConfiguration()
	if cfg == nil {
		// Fleet selection errors can't be recovered from.
		return err
	}
	if err != nil {
		// Only warn if there's an actual context configured
		if cfg.Bosun.ActiveContextName() != "" {
			slog.Warn("Fail to load global/context configuration", slogs.Error, err)
		}
	}
	app := view.NewApp(cfg)
	app.SetAgentOpener(loop.Open)
	if app.Config.Bosun.DefaultView != "" {
		app.Config.SetActiveView(app.Config.Bosun.DefaultView)
	}

	if err := app.Init(version, int(*bosunFlags.RefreshRate)); err != nil {
		return err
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
	bosunCfg := config.NewConfig(k8sCfg)
	var errs error

	// Fleets live in the config file, so load it before dialing anything.
	if err := bosunCfg.Load(config.AppConfigFile, false); err != nil {
		errs = errors.Join(errs, err)
	}
	sel, err := bosunCfg.ResolveFleet(bosunFlags, k8sFlags)
	if err != nil {
		return nil, fmt.Errorf("fleet selection failed: %w", err)
	}
	bosunCfg.SetFleetSelection(sel)
	if sel.Current != "" {
		// Single cluster startup runs unchanged against the current context.
		k8sFlags.Context = &sel.Current
	}

	conn, err := client.InitConnection(k8sCfg, slog.Default())
	if err != nil {
		errs = errors.Join(errs, err)
	}
	bosunCfg.SetConnection(conn)

	bosunCfg.Bosun.Override(bosunFlags)
	if err := bosunCfg.Refine(k8sFlags, bosunFlags, k8sCfg); err != nil {
		slog.Error("Fail to refine bosun config", slogs.Error, err)
		errs = errors.Join(errs, err)
	}

	// Try to access server version if that fail. Connectivity issue?
	// Skip connectivity checks if no context is configured
	if bosunCfg.Bosun.ActiveContextName() != "" {
		if !conn.CheckConnectivity() {
			ctx := bosunCfg.Bosun.ActiveContextName()
			errs = errors.Join(errs, fmt.Errorf("cannot connect to context: %s", ctx))
		}
		if !conn.ConnectionOK() {
			slog.Warn("💣 Kubernetes connectivity toast!")
			errs = errors.Join(errs, fmt.Errorf("k8s connection failed for context: %s", bosunCfg.Bosun.ActiveContextName()))
		} else {
			slog.Info("✅ Kubernetes connectivity OK")
		}
	} else {
		slog.Info("No context configured")
	}

	if err := bosunCfg.Save(false); err != nil {
		slog.Error("Bosun config save failed", slogs.Error, err)
		errs = errors.Join(errs, err)
	}

	return bosunCfg, errs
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

func initBosunFlags() {
	bosunFlags = config.NewFlags()
	rootCmd.Flags().Float32VarP(
		bosunFlags.RefreshRate,
		"refresh", "r",
		config.DefaultRefreshRate,
		"Specify the default refresh rate as a float (sec)",
	)
	rootCmd.Flags().StringVarP(
		bosunFlags.LogLevel,
		"logLevel", "l",
		config.DefaultLogLevel,
		"Specify a log level (error, warn, info, debug)",
	)
	rootCmd.Flags().StringVarP(
		bosunFlags.LogFile,
		"logFile", "",
		config.AppLogFile,
		"Specify the log file",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Headless,
		"headless",
		config.DefaultHeadless,
		"Turn Bosun header off (compact 1-row bridge bar)",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Logoless,
		"logoless",
		false,
		"Turn Bosun logo off",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Crumbsless,
		"crumbsless",
		false,
		"Turn Bosun crumbs off",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Splashless,
		"splashless",
		config.DefaultSplashless,
		"Turn Bosun splash screen off",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Invert,
		"invert",
		false,
		"Invert skin (dark to light, light to dark), preserving colors",
	)
	rootCmd.Flags().BoolVarP(
		bosunFlags.AllNamespaces,
		"all-namespaces", "A",
		false,
		"Launch Bosun in all namespaces",
	)
	rootCmd.Flags().StringVarP(
		bosunFlags.Command,
		"command", "c",
		config.DefaultCommand,
		"Overrides the default resource to load when the application launches",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.ReadOnly,
		"readonly",
		false,
		"Sets readOnly mode by overriding readOnly configuration setting",
	)
	rootCmd.Flags().BoolVar(
		bosunFlags.Write,
		"write",
		false,
		"Sets write mode by overriding the readOnly configuration setting",
	)
	rootCmd.Flags().StringVar(
		bosunFlags.ScreenDumpDir,
		"screen-dump-dir",
		"",
		"Sets a path to a dir for a screen dumps",
	)
	rootCmd.Flags().StringSliceVar(
		bosunFlags.Contexts,
		"contexts",
		nil,
		"Comma separated kubeconfig contexts to connect to at once (repeatable)",
	)
	rootCmd.Flags().StringVar(
		bosunFlags.Fleet,
		"fleet",
		"",
		"The name of a fleet of contexts defined in the Bosun config",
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
		"Unix domain socket path for the bosun daemon",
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
		"Workspace ID to attach to on the bosun daemon",
	)
	rootCmd.Flags().DurationVar(
		&daemonFlags.IdleTimeout,
		"idle-timeout",
		defaultIdleTimeout,
		"Idle timeout for a spawned bosun daemon (0 disables)",
	)
}

func resolveDaemonOptions(c *cobra.Command, opts DaemonOptions) DaemonOptions {
	if strings.TrimSpace(opts.Workspace) == "" {
		opts.Workspace = defaultWorkspaceName
	}
	if !opts.Ephemeral && (c == nil || !c.Flags().Changed("ephemeral")) {
		if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(envBosunEphemeral))); err == nil && v {
			opts.Ephemeral = true
		}
	}
	if bosunFlags != nil {
		if !opts.ReadOnly && bosunFlags.ReadOnly != nil && *bosunFlags.ReadOnly {
			opts.ReadOnly = true
		}
		if !opts.Write && bosunFlags.Write != nil && *bosunFlags.Write {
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
