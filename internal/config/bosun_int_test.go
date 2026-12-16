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

func Test_bosunOverrides(t *testing.T) {
	var (
		trueVal  = true
		falseVal = false
		cmd      = "po"
		dir      = "/tmp/blee"
	)

	uu := map[string]struct {
		k                  *Bosun
		rate               float32
		ro, hl, cl, sl, ll bool
	}{
		"plain": {
			k: &Bosun{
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
			k: &Bosun{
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
			k: &Bosun{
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
			k: &Bosun{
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
			k: &Bosun{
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
			e: "/tmp/bosun-test/screen-dumps",
		},
		"override": {
			dir: "/tmp/bosun-test/sd",
			e:   "/tmp/bosun-test/sd",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			cfg := NewConfig(nil)
			require.NoError(t, cfg.Load("testdata/configs/bosun.yaml", true))

			cfg.Bosun.manualScreenDumpDir = &u.dir
			assert.Equal(t, u.e, cfg.Bosun.AppScreenDumpDir())
		})
	}
}

func Test_bosunExplicitFlagOverrides(t *testing.T) {
	b := &Bosun{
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

func Test_bosunUIDefaultsAndOmittedKeys(t *testing.T) {
	// Splash on and animations on for a new config.
	nb := NewBosun(nil, nil)
	assert.False(t, nb.IsSplashless())
	assert.False(t, nb.IsOneLine())
	assert.True(t, nb.HasAnimations())

	uu := map[string]struct {
		yaml                   string
		splashless, one, anims bool
	}{
		"omitted":      {yaml: "bosun:\n  ui:\n    headless: true\n", anims: true},
		"no-ui":        {yaml: "bosun:\n  refreshRate: 2\n", anims: true},
		"saved":        {yaml: "bosun:\n  ui:\n    splashless: true\n    oneLine: true\n    animations: false\n", splashless: true, one: true},
		"anims-on":     {yaml: "bosun:\n  ui:\n    animations: true\n", anims: true},
		"explicit-off": {yaml: "bosun:\n  ui:\n    splashless: false\n" + "    animations: false\n"},
	}
	for name, u := range uu {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bosun.yaml")
			require.NoError(t, os.WriteFile(path, []byte(u.yaml), 0o600))
			cfg := NewConfig(nil)
			require.NoError(t, cfg.Load(path, true))
			assert.Equal(t, u.splashless, cfg.Bosun.IsSplashless())
			assert.Equal(t, u.one, cfg.Bosun.IsOneLine())
			assert.Equal(t, u.anims, cfg.Bosun.HasAnimations())
		})
	}
}

func Test_bosunSplashlessFlagWins(t *testing.T) {
	b := NewBosun(nil, nil)
	f := NewFlags()
	*f.Splashless = true
	f.SplashlessSet = true
	b.Override(f)
	assert.True(t, b.IsSplashless())
}
