// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

const (
	// DefaultRefreshRate represents the refresh interval.
	DefaultRefreshRate float32 = 2.0 // secs

	// DefaultLogLevel represents the default log level.
	DefaultLogLevel = "info"

	// DefaultCommand represents the default command to run.
	DefaultCommand = ""

	// DefaultHeadless turns the expanded 7-row header off by default in favor of
	// the compact 1-row bridge bar.
	DefaultHeadless = true

	// DefaultSplashless keeps the startup splash screen on by default.
	DefaultSplashless = false
)

// Flags represents Bosun configuration flags.
type Flags struct {
	RefreshRate   *float32
	LogLevel      *string
	LogFile       *string
	Headless      *bool
	HeadlessSet   bool
	Logoless      *bool
	Command       *string
	AllNamespaces *bool
	ReadOnly      *bool
	Write         *bool
	Crumbsless    *bool
	Splashless    *bool
	SplashlessSet bool
	Invert        *bool
	ScreenDumpDir *string
	// Contexts is the ad-hoc fleet from --contexts.
	Contexts *[]string
	// Fleet is the config fleet name from --fleet.
	Fleet *string
}

// NewFlags returns new configuration flags.
func NewFlags() *Flags {
	return &Flags{
		RefreshRate:   float32Ptr(DefaultRefreshRate),
		LogLevel:      strPtr(DefaultLogLevel),
		LogFile:       strPtr(AppLogFile),
		Headless:      boolPtr(DefaultHeadless),
		Logoless:      boolPtr(false),
		Command:       strPtr(DefaultCommand),
		AllNamespaces: boolPtr(false),
		ReadOnly:      boolPtr(false),
		Write:         boolPtr(false),
		Crumbsless:    boolPtr(false),
		Splashless:    boolPtr(DefaultSplashless),
		Invert:        boolPtr(false),
		ScreenDumpDir: strPtr(AppDumpsDir),
		Contexts:      &[]string{},
		Fleet:         strPtr(""),
	}
}

func boolPtr(b bool) *bool {
	return &b
}

func float32Ptr(f float32) *float32 {
	return &f
}

func strPtr(s string) *string {
	return &s
}
