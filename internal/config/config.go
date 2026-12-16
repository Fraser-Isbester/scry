// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/config/json"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
	"gopkg.in/yaml.v3"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

// Config tracks Bosun configuration options.
type Config struct {
	Bosun    *Bosun `yaml:"bosun" json:"bosun"`
	conn     client.Connection
	settings data.KubeSettings
	fleet    FleetSelection
	mx       sync.RWMutex
}

// NewConfig creates a new default config.
func NewConfig(ks data.KubeSettings) *Config {
	return &Config{
		settings: ks,
		Bosun:    NewBosun(nil, ks),
	}
}

// IsReadOnly returns true if Bosun is running in read-only mode.
func (c *Config) IsReadOnly() bool {
	return c.Bosun.IsReadOnly()
}

// IsReadOnlyFor returns true if the given context is read-only.
func (c *Config) IsReadOnlyFor(contextName string) bool {
	return c.Bosun.IsReadOnlyFor(contextName)
}

// ActiveClusterName returns the corresponding cluster name.
func (c *Config) ActiveClusterName(contextName string) (string, error) {
	ct, err := c.settings.GetContext(contextName)
	if err != nil {
		return "", err
	}

	return ct.Cluster, nil
}

// ContextHotkeysPath returns a context specific hotkeys file spec.
func (c *Config) ContextHotkeysPath() string {
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return ""
	}

	return AppContextHotkeysFile(ct.ClusterName, c.Bosun.ActiveContextName())
}

// ContextAliasesPath returns a context specific aliases file spec.
func (c *Config) ContextAliasesPath() string {
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return ""
	}

	return AppContextAliasesFile(ct.GetClusterName(), c.Bosun.ActiveContextName())
}

// ContextPluginsPath returns a context specific plugins file spec.
func (c *Config) ContextPluginsPath() (string, error) {
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return "", err
	}

	return AppContextPluginsFile(ct.GetClusterName(), c.Bosun.ActiveContextName()), nil
}

func setK8sTimeout(flags *genericclioptions.ConfigFlags, d time.Duration) {
	v := d.String()
	flags.Timeout = &v
}

// Refine the configuration based on cli args.
func (c *Config) Refine(flags *genericclioptions.ConfigFlags, bosunFlags *Flags, cfg *client.Config) error {
	if flags == nil {
		return nil
	}

	if !isStringSet(flags.Timeout) {
		if d, err := time.ParseDuration(c.Bosun.APIServerTimeout); err == nil {
			setK8sTimeout(flags, d)
		} else {
			setK8sTimeout(flags, client.DefaultCallTimeoutDuration)
		}
	}
	if isStringSet(flags.Context) {
		if _, err := c.Bosun.ActivateContext(*flags.Context); err != nil {
			return fmt.Errorf("k8sflags. unable to activate context %q: %w", *flags.Context, err)
		}
	} else {
		n, err := cfg.CurrentContextName()
		if err != nil {
			return fmt.Errorf("unable to retrieve kubeconfig current context %q: %w", n, err)
		}

		if n != "" {
			_, err = c.Bosun.ActivateContext(n)
			if err != nil {
				return fmt.Errorf("unable to activate context %q: %w", n, err)
			}
		} else {
			slog.Debug("No context set, skipping context activation")
		}
	}
	if c.Bosun.ActiveContextName() != "" {
		slog.Debug("Using active context", slogs.Context, c.Bosun.ActiveContextName())
	}

	var ns string
	switch {
	case bosunFlags != nil && IsBoolSet(bosunFlags.AllNamespaces):
		ns = client.NamespaceAll
		c.ResetActiveView()
	case isStringSet(flags.Namespace):
		ns = *flags.Namespace
		c.ResetActiveView()
	default:
		nss, err := c.Bosun.ActiveContextNamespace()
		if err != nil {
			return err
		}
		ns = nss
	}
	if ns == "" {
		ns = client.DefaultNamespace
	}
	if err := c.SetActiveNamespace(ns); err != nil {
		return err
	}

	return data.EnsureDirPath(c.Bosun.AppScreenDumpDir(), data.DefaultDirMod)
}

// Reset resets the context to the new current context/cluster.
func (c *Config) Reset() {
	c.Bosun.Reset()
}

func (c *Config) ActivateContext(n string) (*data.Context, error) {
	ct, err := c.Bosun.ActivateContext(n)
	if err != nil {
		return nil, fmt.Errorf("set current context failed. %w", err)
	}

	return ct, nil
}

// CurrentContext fetch the configuration active context.
func (c *Config) CurrentContext() (*data.Context, error) {
	return c.Bosun.ActiveContext()
}

// ActiveNamespace returns the active namespace in the current context.
// If none found return the empty ns.
func (c *Config) ActiveNamespace() string {
	ns, err := c.Bosun.ActiveContextNamespace()
	if err != nil {
		slog.Error("Unable to assert active namespace. Using default", slogs.Error, err)
		ns = client.DefaultNamespace
	}

	return ns
}

// FavNamespaces returns fav namespaces in the current context.
func (c *Config) FavNamespaces() []string {
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return nil
	}
	ct.Validate(c.conn, c.Bosun.getActiveContextName(), ct.ClusterName)

	return ct.Namespace.Favorites
}

// SetActiveNamespace set the active namespace in the current context.
func (c *Config) SetActiveNamespace(ns string) error {
	if ns == client.NotNamespaced {
		slog.Debug("No namespace given. skipping!", slogs.Namespace, ns)
		return nil
	}
	// If no context is configured, skip setting active namespace
	if c.Bosun.ActiveContextName() == "" {
		slog.Debug("No context configured, skipping set active namespace")
		return nil
	}
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return err
	}

	return ct.Namespace.SetActive(ns, c.settings)
}

// ActiveView returns the active view in the current context.
func (c *Config) ActiveView() string {
	ct, err := c.Bosun.ActiveContext()
	if err != nil {
		return data.DefaultView
	}
	v := ct.View.Active
	if c.Bosun.manualCommand != nil && *c.Bosun.manualCommand != "" {
		v = *c.Bosun.manualCommand
		// We reset the manualCommand property because
		// the command-line switch should only be considered once,
		// on startup.
		*c.Bosun.manualCommand = ""
	}

	return v
}

func (c *Config) ResetActiveView() {
	if isStringSet(c.Bosun.manualCommand) {
		return
	}
	v := c.ActiveView()
	if v == "" {
		return
	}
	p := cmd.NewInterpreter(v)
	if p.HasNS() {
		c.SetActiveView(p.Cmd())
	}
}

// SetActiveView sets current context active view.
func (c *Config) SetActiveView(view string) {
	if ct, err := c.Bosun.ActiveContext(); err == nil {
		ct.View.Active = view
	}
}

// GetConnection return an api server connection.
func (c *Config) GetConnection() client.Connection {
	c.mx.RLock()
	defer c.mx.RUnlock()

	return c.conn
}

// SetConnection set an api server connection.
// A connection is bound to one context, so the kube settings are repointed to
// the connection's own config.
func (c *Config) SetConnection(conn client.Connection) {
	c.mx.Lock()
	defer c.mx.Unlock()

	c.conn = conn
	if conn == nil {
		return
	}
	if cc := conn.Config(); cc != nil {
		c.settings = cc
	}
	c.Bosun.resetConnection(conn, c.settings)
}

func (c *Config) ActiveContextName() string {
	return c.Bosun.ActiveContextName()
}

func (c *Config) Merge(c1 *Config) {
	c.Bosun.Merge(c1.Bosun)
}

// Load loads Bosun configuration from file.
func (c *Config) Load(path string, force bool) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := c.Save(force); err != nil {
			return err
		}
	}
	bb, err := os.ReadFile(path)
	if err != nil {
		// No file says nothing of writes. One that can't be read may.
		c.Bosun.setMainUnread(!errors.Is(err, fs.ErrNotExist))
		return err
	}
	var errs error
	if err := data.JSONValidator.Validate(json.BosunSchema, bb); err != nil {
		errs = errors.Join(errs, fmt.Errorf("bosun config file %q load failed:\n%w", path, err))
	}

	var cfg Config
	decodeErr := yaml.Unmarshal(bb, &cfg)
	if decodeErr != nil {
		errs = errors.Join(errs, fmt.Errorf("main config.yaml load failed: %w", decodeErr))
	}
	var roErr error
	if decodeErr == nil {
		if roErr = data.CheckReadOnly(bb); roErr != nil {
			errs = errors.Join(errs, fmt.Errorf("bosun config file %q: %w", path, roErr))
		}
	}
	noRoot := cfg.Bosun == nil && len(bytes.TrimSpace(bb)) > 0
	// Fail closed: an existing config that could not be read must not silently
	// leave writes enabled, whatever a context says of its own.
	c.Bosun.setMainUnread(decodeErr != nil || roErr != nil || noRoot)
	if noRoot {
		errs = errors.Join(errs, fmt.Errorf("bosun config file %q missing required \"bosun\" root key", path))
	}
	c.Merge(&cfg)

	return errs
}

// Save configuration to disk.
func (c *Config) Save(force bool) error {
	contextName := c.Bosun.ActiveContextName()
	// Skip saving if no context is configured
	if contextName == "" {
		slog.Debug("No context configured, skipping config save")
		return nil
	}
	clusterName, err := c.ActiveClusterName(contextName)
	if err != nil {
		return fmt.Errorf("unable to locate associated cluster for context %q: %w", contextName, err)
	}
	c.Validate(contextName, clusterName)
	if err := c.Bosun.Save(contextName, clusterName, force); err != nil {
		return err
	}
	if _, err := os.Stat(AppConfigFile); errors.Is(err, fs.ErrNotExist) {
		return c.SaveFile(AppConfigFile)
	}

	return nil
}

// SaveFile Bosun configuration to disk.
func (c *Config) SaveFile(path string) error {
	if err := data.EnsureDirPath(path, data.DefaultDirMod); err != nil {
		return err
	}

	if err := data.SaveYAML(path, c); err != nil {
		slog.Error("Unable to save Bosun config file", slogs.Error, err)
		return err
	}

	slog.Info("[CONFIG] Saving Bosun config to disk", slogs.Path, path)
	return nil
}

// Validate the configuration.
func (c *Config) Validate(contextName, clusterName string) {
	if c.Bosun == nil {
		c.Bosun = NewBosun(c.conn, c.settings)
	}
	c.Bosun.Validate(c.conn, contextName, clusterName)
}

// Dump for debug...
func (c *Config) Dump(msg string) {
	ct, err := c.Bosun.ActiveContext()
	if err == nil {
		bb, _ := yaml.Marshal(ct)
		fmt.Printf("Dump: %q\n%s\n", msg, string(bb))
	} else {
		fmt.Println("BOOM!", err)
	}
}
