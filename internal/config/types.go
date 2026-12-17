// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

const (
	defaultRefreshRate  = 2
	defaultMaxConnRetry = 5

	// CPU tracks cpu usage.
	CPU = "cpu"

	// MEM tracks memory usage.
	MEM = "memory"
)

// UI tracks ui specific configs.
type UI struct {
	// EnableMouse toggles mouse support.
	EnableMouse bool `json:"enableMouse" yaml:"enableMouse"`

	// Headless toggles top header display.
	Headless bool `json:"headless" yaml:"headless"`

	// LogoLess toggles bosun logo.
	Logoless bool `json:"logoless" yaml:"logoless"`

	// Crumbsless toggles nav crumb display.
	Crumbsless bool `json:"crumbsless" yaml:"crumbsless"`

	// Splashless disables the splash screen on startup.
	Splashless bool `json:"splashless" yaml:"splashless"`

	// OneLine keeps the single-line header bar instead of the three-line one.
	OneLine bool `json:"oneLine" yaml:"oneLine"`

	// Animations toggles short UI animations. A config omitting it reads true.
	Animations bool `json:"animations" yaml:"animations"`

	// Reactive toggles reactive ui changes.
	Reactive bool `json:"reactive" yaml:"reactive"`

	// NoIcons toggles icons display.
	NoIcons bool `json:"noIcons" yaml:"noIcons"`

	// Invert inverts all skin colors using Oklch lightness inversion.
	Invert bool `json:"invert" yaml:"invert"`

	// Skin reference the general bosun skin name.
	// Can be overridden per context.
	Skin string `json:"skin" yaml:"skin,omitempty"`

	// Logo represents custom header ascii art.
	// Can be overridden per context.
	Logo string `json:"logo" yaml:"logo,omitempty"`

	// DefaultsToFullScreen toggles fullscreen on views like logs, yaml, details.
	DefaultsToFullScreen bool `json:"defaultsToFullScreen" yaml:"defaultsToFullScreen"`

	// UseFullGVRTitle toggles the display of full GVR (group/version/resource) vs R in views title.
	UseFullGVRTitle bool `json:"useFullGVRTitle" yaml:"useFullGVRTitle"`

	manualHeadless   *bool
	manualLogoless   *bool
	manualCrumbsless *bool
	manualSplashless *bool
	manualInvert     *bool
}

// NewUI returns UI settings with Bosun's defaults (headless header, splash
// screen on, animations on).
func NewUI() UI {
	return UI{
		Headless:   true,
		Splashless: DefaultSplashless,
		Animations: true,
	}
}
