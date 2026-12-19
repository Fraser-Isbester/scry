// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

func TestScryReload(t *testing.T) {
	config.AppConfigDir = testDir

	cl, ct := "cl-1", "ct-1-1"

	uu := map[string]struct {
		k      *config.Scry
		cl, ct string
		err    error
	}{
		"no-context": {
			k: config.NewScry(
				mock.NewMockConnection(),
				mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{
					ClusterName: &cl,
					Context:     &ct,
				}),
			),
			err: errors.New(`no active context available`),
		},
		"set-context": {
			k: config.NewScry(
				mock.NewMockConnection(),
				mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{
					ClusterName: &cl,
					Context:     &ct,
				}),
			),
			ct: "ct-1-1",
			cl: "cl-1",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			_, _ = u.k.ActivateContext(u.ct)
			assert.Equal(t, u.err, u.k.Reload())
			ct, err := u.k.ActiveContext()
			assert.Equal(t, u.err, err)
			if err == nil {
				assert.Equal(t, u.cl, ct.ClusterName)
			}
		})
	}
}

func TestScryLogoConcurrentMerge(t *testing.T) {
	k := mock.NewMockConfig(t).Scry
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			k.Merge(&config.Scry{UI: config.UI{Logo: "GLOBAL"}})
		}
	})
	wg.Go(func() {
		for range 200 {
			assert.Contains(t, []string{"", "GLOBAL"}, k.Logo())
		}
	})
	wg.Wait()
}

func TestScryLogoConcurrentReload(t *testing.T) {
	k := mock.NewMockConfig(t).Scry
	k.UI.Logo = "GLOBAL"
	_, err := k.ActivateContext("ct-1-1")
	require.NoError(t, err)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			assert.NoError(t, k.Reload())
		}
	})
	wg.Go(func() {
		for range 200 {
			assert.Equal(t, "GLOBAL", k.Logo())
		}
	})
	wg.Wait()
}

func TestScryMerge(t *testing.T) {
	cl, ct := "cl-1", "ct-1-1"

	uu := map[string]struct {
		k1, k2 *config.Scry
		ek     *config.Scry
	}{
		"no-opt": {
			k1: config.NewScry(
				mock.NewMockConnection(),
				mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{
					ClusterName: &cl,
					Context:     &ct,
				}),
			),
			ek: config.NewScry(
				mock.NewMockConnection(),
				mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{
					ClusterName: &cl,
					Context:     &ct,
				}),
			),
		},
		"override": {
			k1: &config.Scry{
				LiveViewAutoRefresh: false,
				ScreenDumpDir:       "",
				RefreshRate:         0,
				MaxConnRetry:        0,
				ReadOnly:            false,
				NoExitOnCtrlC:       false,
				UI:                  config.UI{},
				SkipLatestRevCheck:  false,
				DisablePodCounting:  false,
				ShellPod:            new(config.ShellPod),
				Logger:              config.Logger{},
				Thresholds:          nil,
			},
			k2: &config.Scry{
				LiveViewAutoRefresh: true,
				MaxConnRetry:        100,
				ShellPod:            config.NewShellPod(),
			},
			ek: &config.Scry{
				LiveViewAutoRefresh: true,
				ScreenDumpDir:       "",
				RefreshRate:         0,
				MaxConnRetry:        100,
				ReadOnly:            false,
				NoExitOnCtrlC:       false,
				UI:                  config.UI{},
				SkipLatestRevCheck:  false,
				DisablePodCounting:  false,
				ShellPod:            config.NewShellPod(),
				Logger:              config.Logger{},
				Thresholds:          nil,
			},
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			u.k1.Merge(u.k2)
			assert.Equal(t, u.ek, u.k1)
		})
	}
}

func TestContextScreenDumpDir(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Scry.ActivateContext("ct-1-1")

	require.NoError(t, err)
	require.NoError(t, cfg.Load("testdata/configs/scry.yaml", true))
	assert.Equal(t, "/tmp/scry-test/screen-dumps/cl-1/ct-1-1", cfg.Scry.ContextScreenDumpDir())
}

func TestAppScreenDumpDir(t *testing.T) {
	cfg := mock.NewMockConfig(t)

	require.NoError(t, cfg.Load("testdata/configs/scry.yaml", true))
	assert.Equal(t, "/tmp/scry-test/screen-dumps", cfg.Scry.AppScreenDumpDir())
}

func TestScryLogo(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	cfg.Scry.UI.Logo = "GLOBAL\nLOGO"

	assert.Equal(t, "GLOBAL\nLOGO", cfg.Scry.Logo())

	ct, err := cfg.Scry.ActivateContext("ct-1-1")
	require.NoError(t, err)
	assert.Equal(t, "GLOBAL\nLOGO", cfg.Scry.Logo())

	ct.Logo = "CTX\nLOGO"
	assert.Equal(t, "CTX\nLOGO", cfg.Scry.Logo())

	ct.Logo = "  \n\t"
	assert.Equal(t, "GLOBAL\nLOGO", cfg.Scry.Logo())

	cfg.Scry.UI.Logo = ""
	assert.Empty(t, cfg.Scry.Logo())
}
