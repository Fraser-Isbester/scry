// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/slogs"
)

type gpuVendors map[string]string

// KnownGPUVendors tracks a set of known GPU vendors.
var KnownGPUVendors = gpuVendors{
	"nvidia":        "nvidia.com/gpu",
	"nvidia-shared": "nvidia.com/gpu.shared",
	"amd":           "amd.com/gpu",
	"intel":         "gpu.intel.com/i915",
}

// Bosun tracks Bosun configuration options.
type Bosun struct {
	LiveViewAutoRefresh bool              `json:"liveViewAutoRefresh" yaml:"liveViewAutoRefresh"`
	GPUVendors          gpuVendors        `json:"gpuVendors" yaml:"gpuVendors"`
	ScreenDumpDir       string            `json:"screenDumpDir" yaml:"screenDumpDir,omitempty"`
	RefreshRate         float32           `json:"refreshRate" yaml:"refreshRate"`
	APIServerTimeout    string            `json:"apiServerTimeout" yaml:"apiServerTimeout"`
	MaxConnRetry        int32             `json:"maxConnRetry" yaml:"maxConnRetry"`
	ReadOnly            bool              `json:"readOnly" yaml:"readOnly"`
	NoExitOnCtrlC       bool              `json:"noExitOnCtrlC" yaml:"noExitOnCtrlC"`
	PortForwardAddress  string            `json:"portForwardAddress" yaml:"portForwardAddress"`
	UI                  UI                `json:"ui" yaml:"ui"`
	SkipLatestRevCheck  bool              `json:"skipLatestRevCheck" yaml:"skipLatestRevCheck"`
	DisablePodCounting  bool              `json:"disablePodCounting" yaml:"disablePodCounting"`
	ShellPod            *ShellPod         `json:"shellPod" yaml:"shellPod"`
	Logger              Logger            `json:"logger" yaml:"logger"`
	Thresholds          Threshold         `json:"thresholds" yaml:"thresholds"`
	DefaultView         string            `json:"defaultView" yaml:"defaultView"`
	Fleets              map[string]*Fleet `json:"fleets,omitempty" yaml:"fleets,omitempty"`
	Istio               *Istio            `json:"istio,omitempty" yaml:"istio,omitempty"`
	Agent               *Agent            `json:"agent,omitempty" yaml:"agent,omitempty"`
	Metrics             *Metrics          `json:"metrics,omitempty" yaml:"metrics,omitempty"`
	FleetView           *FleetView        `json:"fleetView,omitempty" yaml:"fleetView,omitempty"`
	agentErr            error
	manualRefreshRate   float32
	manualReadOnly      *bool
	manualCommand       *string
	manualScreenDumpDir *string
	refreshRateWarned   bool
	dir                 *data.Dir
	activeContextName   string
	activeConfig        *data.Config
	// activeConfigOf names the context activeConfig was loaded for. It trails
	// activeContextName while a switch is loading the next configuration.
	activeConfigOf string
	// activeUnread is set while the configuration of the active context could
	// not be loaded: what it says of writes is not known.
	activeUnread bool
	// mainUnread is set while the main configuration could not be loaded, which
	// leaves unknown what it says of writes on any context.
	mainUnread    bool
	conn          client.Connection
	ks            data.KubeSettings
	mx            sync.RWMutex
	contextSwitch bool
}

// NewBosun create a new Bosun configuration.
func NewBosun(conn client.Connection, ks data.KubeSettings) *Bosun {
	return &Bosun{
		RefreshRate:        defaultRefreshRate,
		GPUVendors:         make(gpuVendors),
		MaxConnRetry:       defaultMaxConnRetry,
		APIServerTimeout:   client.DefaultCallTimeoutDuration.String(),
		ScreenDumpDir:      AppDumpsDir,
		UI:                 NewUI(),
		Logger:             NewLogger(),
		Thresholds:         NewThreshold(),
		PortForwardAddress: defaultPFAddress(),
		ShellPod:           NewShellPod(),
		dir:                data.NewDir(AppContextsDir),
		conn:               conn,
		ks:                 ks,
	}
}

// UnmarshalYAML seeds default UI settings before decoding so omitted fields
// keep their calm defaults while explicit false values are respected.
func (k *Bosun) UnmarshalYAML(unmarshal func(any) error) error {
	type rawBosun Bosun
	k.UI = NewUI()

	return unmarshal((*rawBosun)(k))
}

func (k *Bosun) ToggleContextSwitch(b bool) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.contextSwitch = b
}

func (k *Bosun) getContextSwitch() bool {
	k.mx.Lock()
	defer k.mx.Unlock()

	return k.contextSwitch
}

func (k *Bosun) resetConnection(conn client.Connection, ks data.KubeSettings) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.conn, k.ks = conn, ks
}

// ContextProxy returns the proxy configured for a given context, or nil if
// the context has none.
func (k *Bosun) ContextProxy(contextName string) (func(*http.Request) (*url.URL, error), error) {
	ct, err := k.peekContext(contextName)
	if err != nil {
		return nil, err
	}
	if ct == nil || ct.Proxy == nil {
		return nil, nil
	}

	return proxyFunc(ct.Proxy.Address), nil
}

func proxyFunc(address string) func(*http.Request) (*url.URL, error) {
	return func(*http.Request) (*url.URL, error) {
		slog.Debug("Using proxy address", slogs.Address, address)
		return url.Parse(address)
	}
}

// Save saves the bosun config to disk.
func (k *Bosun) Save(contextName, clusterName string, force bool) error {
	k.mx.RLock()
	cfg, of, unread := k.activeConfig, k.activeConfigOf, k.activeUnread
	k.mx.RUnlock()
	// Only a configuration read for this very context may be written to its
	// file: one that failed to load must not be overwritten with defaults, and
	// mid-switch the loaded one may still be another context's.
	if cfg == nil || cfg.Context == nil || of != contextName || unread {
		return fmt.Errorf("configuration of context %q is not loaded: not saving it", contextName)
	}

	path := filepath.Join(
		AppContextsDir,
		data.SanitizeContextSubpath(clusterName, contextName),
		data.MainConfigFile,
	)

	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || force {
		slog.Debug("[CONFIG] Saving context config to disk",
			slogs.Path, path,
			slogs.Cluster, cfg.Context.GetClusterName(),
			slogs.Context, contextName,
		)
		return k.dir.Save(path, cfg)
	}

	return nil
}

// Merge merges bosun configs.
func (k *Bosun) Merge(k1 *Bosun) {
	if k1 == nil {
		return
	}
	k.mx.Lock()
	defer k.mx.Unlock()

	for k, v := range k1.GPUVendors {
		KnownGPUVendors[k] = v
	}

	k.LiveViewAutoRefresh = k1.LiveViewAutoRefresh
	k.DefaultView = k1.DefaultView
	k.ScreenDumpDir = k1.ScreenDumpDir
	k.RefreshRate = k1.RefreshRate
	k.APIServerTimeout = k1.APIServerTimeout
	k.MaxConnRetry = k1.MaxConnRetry
	k.ReadOnly = k1.ReadOnly
	k.NoExitOnCtrlC = k1.NoExitOnCtrlC
	k.PortForwardAddress = k1.PortForwardAddress
	k.UI = k1.UI
	k.SkipLatestRevCheck = k1.SkipLatestRevCheck
	k.DisablePodCounting = k1.DisablePodCounting
	k.ShellPod = k1.ShellPod
	k.Logger = k1.Logger
	if k1.Thresholds != nil {
		k.Thresholds = k1.Thresholds
	}
	if k1.Fleets != nil {
		k.Fleets = k1.Fleets
	}
	if k1.Istio != nil {
		k.Istio = k1.Istio
	}
	if k1.Agent != nil {
		k.Agent = k1.Agent
	}
	if k1.Metrics != nil {
		k.Metrics = k1.Metrics
	}
	if k1.FleetView != nil {
		k.FleetView = k1.FleetView
	}
}

// AppScreenDumpDir fetch screen dumps dir.
func (k *Bosun) AppScreenDumpDir() string {
	d := k.ScreenDumpDir
	if isStringSet(k.manualScreenDumpDir) {
		d = *k.manualScreenDumpDir
		k.ScreenDumpDir = d
	}
	if d == "" {
		d = AppDumpsDir
	}

	return d
}

// ContextScreenDumpDir fetch context specific screen dumps dir.
func (k *Bosun) ContextScreenDumpDir() string {
	return filepath.Join(k.AppScreenDumpDir(), k.contextPath())
}

func (k *Bosun) contextPath() string {
	if k.getActiveConfig() == nil {
		return "na"
	}

	return data.SanitizeContextSubpath(
		k.getActiveConfig().Context.GetClusterName(),
		k.ActiveContextName(),
	)
}

// Reset resets configuration and context.
func (k *Bosun) Reset() {
	k.setActiveConfig("", nil)
	k.setActiveContextName("")
}

// ActiveContextNamespace fetch the context active ns.
func (k *Bosun) ActiveContextNamespace() (string, error) {
	// If no context is set, return default namespace
	if k.ActiveContextName() == "" {
		return client.DefaultNamespace, nil
	}
	act, err := k.ActiveContext()
	if err != nil {
		return "", err
	}

	return act.Namespace.Active, nil
}

// ActiveContextName returns the active context name.
func (k *Bosun) ActiveContextName() string {
	return k.getActiveContextName()
}

// ActiveContext returns the currently active context.
func (k *Bosun) ActiveContext() (*data.Context, error) {
	if cfg := k.getActiveConfig(); cfg != nil && cfg.Context != nil {
		return cfg.Context, nil
	}
	ctxName := k.ActiveContextName()
	if ctxName == "" {
		return nil, errors.New("no active context available")
	}
	return k.ActivateContext(ctxName)
}

func (k *Bosun) setActiveConfig(contextName string, c *data.Config) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.activeConfig, k.activeConfigOf = c, contextName
	if c != nil {
		k.activeUnread = false
	}
}

func (k *Bosun) setActiveUnread(b bool) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.activeUnread = b
}

func (k *Bosun) setMainUnread(b bool) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.mainUnread = b
}

func (k *Bosun) isMainUnread() bool {
	k.mx.RLock()
	defer k.mx.RUnlock()

	return k.mainUnread
}

func (k *Bosun) isActiveUnread() bool {
	k.mx.RLock()
	defer k.mx.RUnlock()

	return k.activeUnread
}

func (k *Bosun) getActiveConfig() *data.Config {
	k.mx.RLock()
	defer k.mx.RUnlock()

	return k.activeConfig
}

func (k *Bosun) setActiveContextName(n string) {
	k.mx.Lock()
	defer k.mx.Unlock()

	k.activeContextName = n
}

func (k *Bosun) getActiveContextName() string {
	k.mx.RLock()
	defer k.mx.RUnlock()

	return k.activeContextName
}

// ContextFor returns the configuration of a context, which need not be the
// active one, without making it so. A context that has none stored yet is
// given the defaults.
func (k *Bosun) ContextFor(contextName string) (*data.Context, error) {
	if contextName == "" || contextName == k.ActiveContextName() {
		return k.ActiveContext()
	}

	return k.peekContext(contextName)
}

// ContextNamespace returns the namespace a context is active in once switched
// to, without switching: as ActivateContext has it, the one its kubeconfig
// context names wins over the one saved for it.
func (k *Bosun) ContextNamespace(contextName string) (string, error) {
	if contextName == "" || contextName == k.ActiveContextName() {
		return k.ActiveContextNamespace()
	}
	k.mx.RLock()
	ks := k.ks
	k.mx.RUnlock()
	if ks == nil {
		return "", fmt.Errorf("no configuration available for context %q", contextName)
	}
	kct, err := ks.GetContext(contextName)
	if err != nil {
		return "", err
	}
	if kct.Namespace != client.BlankNamespace {
		return kct.Namespace, nil
	}
	ct, err := k.peekContext(contextName)
	if err != nil {
		return "", err
	}
	if ct.Namespace == nil || ct.Namespace.Active == client.BlankNamespace {
		return client.DefaultNamespace, nil
	}

	return ct.Namespace.Active, nil
}

// peekContext reads the configuration of a context and changes nothing: it
// neither activates the context nor writes its defaults. It is safe to call
// while the active context is being switched, when the active one has no
// configuration loaded for a moment.
func (k *Bosun) peekContext(contextName string) (*data.Context, error) {
	k.mx.RLock()
	ks, dir, active, of := k.ks, k.dir, k.activeConfig, k.activeConfigOf
	k.mx.RUnlock()
	// The loaded configuration is matched by the context it was loaded for,
	// not by the active name: mid-switch the two name different contexts.
	if active != nil && active.Context != nil && contextName == of {
		return active.Context, nil
	}
	if ks == nil || dir == nil {
		return nil, fmt.Errorf("no configuration available for context %q", contextName)
	}
	ct, err := ks.GetContext(contextName)
	if err != nil {
		return nil, err
	}
	cfg, err := dir.Peek(contextName, ct)
	if errors.Is(err, fs.ErrNotExist) {
		return data.NewConfig(ct).Context, nil
	}
	if err != nil {
		return nil, err
	}
	if cfg.Context == nil {
		return data.NewConfig(ct).Context, nil
	}

	return cfg.Context, nil
}

// ActivateContext initializes the active context if not present.
func (k *Bosun) ActivateContext(contextName string) (*data.Context, error) {
	k.setActiveContextName(contextName)
	ct, err := k.ks.GetContext(contextName)
	if err != nil {
		return nil, err
	}

	cfg, err := k.dir.Load(contextName, ct)
	k.setActiveUnread(err != nil)
	if err != nil {
		return nil, err
	}
	k.setActiveConfig(contextName, cfg)

	if cfg.Context.Proxy != nil {
		k.ks.SetProxy(proxyFunc(cfg.Context.Proxy.Address))

		if k.conn != nil && k.conn.Config() != nil {
			// We get on this branch when the user switches the context and bosun
			// already has an API connection object so we just set the proxy to
			// avoid recreation using client.InitConnection
			k.conn.Config().SetProxy(proxyFunc(cfg.Context.Proxy.Address))

			if !k.conn.CheckConnectivity() {
				return nil, fmt.Errorf("unable to connect to context %q", contextName)
			}
		}
	}

	k.Validate(k.conn, contextName, ct.Cluster)
	// If the context specifies a namespace, use it!
	if ns := ct.Namespace; ns != client.BlankNamespace {
		k.getActiveConfig().Context.Namespace.Active = ns
	} else if k.getActiveConfig().Context.Namespace.Active == "" {
		k.getActiveConfig().Context.Namespace.Active = client.DefaultNamespace
	}
	return k.getActiveConfig().Context, nil
}

// Reload reloads the context config from disk.
func (k *Bosun) Reload() error {
	// Switching context skipping reload...
	if k.getContextSwitch() {
		return nil
	}
	ctxName := k.getActiveContextName()
	if ctxName == "" {
		return errors.New("no active context available")
	}
	ct, err := k.ks.GetContext(ctxName)
	if err != nil {
		return err
	}

	cfg, err := k.dir.Load(ctxName, ct)
	if err != nil {
		return err
	}
	// Validated before it is published: validation may fill in the context,
	// which readers of the published configuration look at unlocked.
	cfg.Validate(k.conn, ctxName, ct.Cluster)
	k.setActiveConfig(ctxName, cfg)

	return nil
}

// Override overrides bosun config from cli args.
func (k *Bosun) Override(bosunFlags *Flags) {
	if bosunFlags.RefreshRate != nil && *bosunFlags.RefreshRate != DefaultRefreshRate {
		k.manualRefreshRate = float32(*bosunFlags.RefreshRate)
	}

	if bosunFlags.Headless != nil && (bosunFlags.HeadlessSet || *bosunFlags.Headless != DefaultHeadless) {
		k.UI.manualHeadless = bosunFlags.Headless
	}
	k.UI.manualLogoless = bosunFlags.Logoless
	k.UI.manualCrumbsless = bosunFlags.Crumbsless
	if bosunFlags.Splashless != nil && (bosunFlags.SplashlessSet || *bosunFlags.Splashless != DefaultSplashless) {
		k.UI.manualSplashless = bosunFlags.Splashless
	}
	k.UI.manualInvert = bosunFlags.Invert
	if bosunFlags.ReadOnly != nil && *bosunFlags.ReadOnly {
		k.manualReadOnly = bosunFlags.ReadOnly
	}
	if bosunFlags.Write != nil && *bosunFlags.Write {
		var falseVal bool
		k.manualReadOnly = &falseVal
	}
	k.manualCommand = bosunFlags.Command
	k.manualScreenDumpDir = bosunFlags.ScreenDumpDir
}

// IsHeadless returns headless setting.
func (k *Bosun) IsHeadless() bool {
	if k.UI.manualHeadless != nil {
		return *k.UI.manualHeadless
	}

	return k.UI.Headless
}

// IsLogoless returns logoless setting.
func (k *Bosun) IsLogoless() bool {
	if IsBoolSet(k.UI.manualLogoless) {
		return true
	}

	return k.UI.Logoless
}

// IsCrumbsless returns crumbsless setting.
func (k *Bosun) IsCrumbsless() bool {
	if IsBoolSet(k.UI.manualCrumbsless) {
		return true
	}

	return k.UI.Crumbsless
}

// IsSplashless returns splashless setting.
func (k *Bosun) IsSplashless() bool {
	if k.UI.manualSplashless != nil {
		return *k.UI.manualSplashless
	}

	return k.UI.Splashless
}

// IsOneLine returns true when the single-line header bar is wanted.
func (k *Bosun) IsOneLine() bool {
	return k.UI.OneLine
}

// HasAnimations returns true unless animations are turned off.
func (k *Bosun) HasAnimations() bool {
	return k.UI.Animations
}

// IsInvert returns invert setting.
func (k *Bosun) IsInvert() bool {
	if IsBoolSet(k.UI.manualInvert) {
		return true
	}

	return k.UI.Invert
}

// Logo returns the configured header logo ascii art.
func (k *Bosun) Logo() string {
	if cfg := k.getActiveConfig(); cfg != nil {
		if art := cfg.Logo(); strings.TrimSpace(art) != "" {
			return art
		}
	}
	k.mx.RLock()
	defer k.mx.RUnlock()
	if strings.TrimSpace(k.UI.Logo) == "" {
		return ""
	}

	return k.UI.Logo
}

// GetRefreshRate returns the current refresh rate.
func (k *Bosun) GetRefreshRate() float32 {
	k.mx.Lock()
	defer k.mx.Unlock()

	rate := k.RefreshRate
	if k.manualRefreshRate != 0 {
		rate = k.manualRefreshRate
	}
	if rate < DefaultRefreshRate {
		if !k.refreshRateWarned {
			slog.Warn("Refresh rate is below minimum, capping to minimum value",
				slogs.Requested, float64(rate),
				slogs.Minimum, float64(DefaultRefreshRate))
			k.refreshRateWarned = true
		}
		return DefaultRefreshRate
	}
	return rate
}

// RefreshDuration returns the refresh rate as a time.Duration.
func (k *Bosun) RefreshDuration() time.Duration {
	return time.Duration(k.GetRefreshRate() * float32(time.Second))
}

// IsReadOnly returns the readonly setting.
func (k *Bosun) IsReadOnly() bool {
	ro := k.ReadOnly
	if cfg := k.getActiveConfig(); cfg != nil && cfg.Context.ReadOnly != nil {
		ro = *cfg.Context.ReadOnly
	}
	if k.isActiveUnread() || k.isMainUnread() {
		ro = true
	}
	if k.manualReadOnly != nil {
		ro = *k.manualReadOnly
	}

	return ro
}

// IsReadOnlyFor returns the readonly setting of a given context, which need not
// be the active one. Precedence is that of IsReadOnly: the command line flags,
// then the context's own configuration, then the global setting. A context with
// no configuration file follows the global setting; an existing configuration
// that cannot be read or validated fails closed (read-only), and so does every
// context while the main configuration does not load.
func (k *Bosun) IsReadOnlyFor(contextName string) bool {
	if contextName == "" || contextName == k.ActiveContextName() {
		return k.IsReadOnly()
	}

	ro := k.ReadOnly
	k.mx.RLock()
	ks, dir := k.ks, k.dir
	k.mx.RUnlock()
	if ks != nil && dir != nil {
		if ct, err := ks.GetContext(contextName); err == nil {
			cfg, err := dir.Peek(contextName, ct)
			switch {
			case err == nil && cfg.Context != nil && cfg.Context.ReadOnly != nil:
				ro = *cfg.Context.ReadOnly
			case err != nil && !errors.Is(err, fs.ErrNotExist):
				ro = true
			}
		}
	}
	if k.isMainUnread() {
		ro = true
	}
	if k.manualReadOnly != nil {
		ro = *k.manualReadOnly
	}

	return ro
}

// Validate the current configuration.
func (k *Bosun) Validate(c client.Connection, contextName, clusterName string) {
	if k.RefreshRate <= 0 {
		k.RefreshRate = defaultRefreshRate
	}
	if k.MaxConnRetry <= 0 {
		k.MaxConnRetry = defaultMaxConnRetry
	}

	if a := os.Getenv(envPFAddress); a != "" {
		k.PortForwardAddress = a
	}
	if k.PortForwardAddress == "" {
		k.PortForwardAddress = defaultPFAddress()
	}

	if k.getActiveConfig() == nil {
		_, _ = k.ActivateContext(contextName)
	}
	if k.ShellPod != nil {
		k.ShellPod.Validate()
	}
	k.Logger = k.Logger.Validate()
	k.Thresholds = k.Thresholds.Validate()
	k.validateAgent()

	if cfg := k.getActiveConfig(); cfg != nil {
		cfg.Validate(c, contextName, clusterName)
	}
}
