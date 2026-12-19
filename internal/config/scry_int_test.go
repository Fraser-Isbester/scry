// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_scryOverrides(t *testing.T) {
	var (
		trueVal  = true
		falseVal = false
		cmd      = "po"
		dir      = "/tmp/blee"
	)

	uu := map[string]struct {
		k                  *Scry
		rate               float32
		ro, hl, cl, sl, ll bool
	}{
		"plain": {
			k: &Scry{
				LiveViewAutoRefresh: false,
				ScreenDumpDir:       "",
				RefreshRate:         10.0,
				MaxConnRetry:        0,
				ReadOnly:            false,
				NoExitOnCtrlC:       false,
				UI:                  UI{},
				SkipLatestRevCheck:  false,
				DisablePodCounting:  false,
			},
			rate: 10.0,
		},
		"sub-second": {
			k: &Scry{
				LiveViewAutoRefresh: false,
				ScreenDumpDir:       "",
				RefreshRate:         0.5,
				MaxConnRetry:        0,
				ReadOnly:            false,
				NoExitOnCtrlC:       false,
				UI:                  UI{},
				SkipLatestRevCheck:  false,
				DisablePodCounting:  false,
			},
			rate: 2.0, // minimum enforced
		},
		"set": {
			k: &Scry{
				LiveViewAutoRefresh: false,
				ScreenDumpDir:       "",
				RefreshRate:         10.0,
				MaxConnRetry:        0,
				ReadOnly:            true,
				NoExitOnCtrlC:       false,
				UI: UI{
					Headless:   true,
					Logoless:   true,
					Crumbsless: true,
					Splashless: true,
				},
				SkipLatestRevCheck: false,
				DisablePodCounting: false,
			},
			rate: 10.0,
			ro:   true,
			hl:   true,
			ll:   true,
			cl:   true,
			sl:   true,
		},
		"overrides": {
			k: &Scry{
				LiveViewAutoRefresh: false,
				ScreenDumpDir:       "",
				RefreshRate:         10.0,
				MaxConnRetry:        0,
				ReadOnly:            false,
				NoExitOnCtrlC:       false,
				UI: UI{
					Headless:         false,
					Logoless:         false,
					Crumbsless:       false,
					manualHeadless:   &trueVal,
					manualLogoless:   &trueVal,
					manualCrumbsless: &trueVal,
					manualSplashless: &trueVal,
				},
				SkipLatestRevCheck:  false,
				DisablePodCounting:  false,
				manualRefreshRate:   100.0,
				manualReadOnly:      &trueVal,
				manualCommand:       &cmd,
				manualScreenDumpDir: &dir,
			},
			rate: 100.0,
			ro:   true,
			hl:   true,
			ll:   true,
			cl:   true,
			sl:   true,
		},
		"override-false": {
			k: &Scry{
				RefreshRate: 10.0,
				UI: UI{
					Headless:         true,
					Splashless:       true,
					manualHeadless:   &falseVal,
					manualSplashless: &falseVal,
				},
			},
			rate: 10.0,
			hl:   false,
			sl:   false,
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			assert.InDelta(t, u.rate, u.k.GetRefreshRate(), 0.001)
			assert.Equal(t, u.ro, u.k.IsReadOnly())
			assert.Equal(t, u.cl, u.k.IsCrumbsless())
			assert.Equal(t, u.sl, u.k.IsSplashless())
			assert.Equal(t, u.hl, u.k.IsHeadless())
			assert.Equal(t, u.ll, u.k.IsLogoless())
		})
	}
}

func Test_screenDumpDirOverride(t *testing.T) {
	uu := map[string]struct {
		dir string
		e   string
	}{
		"empty": {
			e: "/tmp/scry-test/screen-dumps",
		},
		"override": {
			dir: "/tmp/scry-test/sd",
			e:   "/tmp/scry-test/sd",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			cfg := NewConfig(nil)
			require.NoError(t, cfg.Load("testdata/configs/scry.yaml", true))

			cfg.Scry.manualScreenDumpDir = &u.dir
			assert.Equal(t, u.e, cfg.Scry.AppScreenDumpDir())
		})
	}
}

func Test_scryExplicitFlagOverrides(t *testing.T) {
	b := &Scry{
		UI: UI{
			Headless:   false,
			Splashless: false,
		},
	}

	// Unset default flags must preserve config's false values.
	f := NewFlags()
	b.Override(f)
	assert.False(t, b.IsHeadless())
	assert.False(t, b.IsSplashless())

	// Explicitly setting --headless=true and --splashless=true overrides config.
	f.HeadlessSet = true
	f.SplashlessSet = true
	*f.Splashless = true
	b.Override(f)
	assert.True(t, b.IsHeadless())
	assert.True(t, b.IsSplashless())
}

func Test_scryUIDefaultsAndOmittedKeys(t *testing.T) {
	// Splash on and animations on for a new config.
	nb := NewScry(nil, nil)
	assert.False(t, nb.IsSplashless())
	assert.False(t, nb.IsOneLine())
	assert.True(t, nb.HasAnimations())

	uu := map[string]struct {
		yaml                   string
		splashless, one, anims bool
	}{
		"omitted":      {yaml: "scry:\n  ui:\n    headless: true\n", anims: true},
		"no-ui":        {yaml: "scry:\n  refreshRate: 2\n", anims: true},
		"saved":        {yaml: "scry:\n  ui:\n    splashless: true\n    oneLine: true\n    animations: false\n", splashless: true, one: true},
		"anims-on":     {yaml: "scry:\n  ui:\n    animations: true\n", anims: true},
		"explicit-off": {yaml: "scry:\n  ui:\n    splashless: false\n" + "    animations: false\n"},
	}
	for name, u := range uu {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "scry.yaml")
			require.NoError(t, os.WriteFile(path, []byte(u.yaml), 0o600))
			cfg := NewConfig(nil)
			require.NoError(t, cfg.Load(path, true))
			assert.Equal(t, u.splashless, cfg.Scry.IsSplashless())
			assert.Equal(t, u.one, cfg.Scry.IsOneLine())
			assert.Equal(t, u.anims, cfg.Scry.HasAnimations())
		})
	}
}

func Test_scrySplashlessFlagWins(t *testing.T) {
	b := NewScry(nil, nil)
	f := NewFlags()
	*f.Splashless = true
	f.SplashlessSet = true
	b.Override(f)
	assert.True(t, b.IsSplashless())
}
