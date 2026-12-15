// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitLogLoc(t *testing.T) {
	tmp, err := config.UserTmpDir()
	require.NoError(t, err)

	uu := map[string]struct {
		dir string
		e   string
	}{
		"log-env": {
			dir: "/tmp/test/bosun/logs",
			e:   "/tmp/test/bosun/logs/bosun.log",
		},
		"xdg-env": {
			dir: "/tmp/test/xdg-state",
			e:   "/tmp/test/xdg-state/bosun/bosun.log",
		},
		"cfg-env": {
			dir: "/tmp/test/bosun-test",
			e:   filepath.Join(tmp, "bosun.log"),
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			require.NoError(t, os.Unsetenv(config.EnvLogsDir))
			require.NoError(t, os.Unsetenv("XDG_STATE_HOME"))
			require.NoError(t, os.Unsetenv(config.EnvConfigDir))
			switch k {
			case "log-env":
				require.NoError(t, os.Setenv(config.EnvLogsDir, u.dir))
			case "xdg-env":
				require.NoError(t, os.Setenv("XDG_STATE_HOME", u.dir))
				xdg.Reload()
			case "cfg-env":
				require.NoError(t, os.Setenv(config.EnvConfigDir, u.dir))
			}
			err := config.InitLogLoc()
			require.NoError(t, err)
			assert.Equal(t, u.e, config.AppLogFile)
			require.NoError(t, os.RemoveAll(config.AppLogFile))
		})
	}
}

func TestSkinFileFromName(t *testing.T) {
	config.AppSkinsDir = testDir + "/skins"
	defer require.NoError(t, os.RemoveAll(testDir+"/skins"))

	uu := map[string]struct {
		n string
		e string
	}{
		"empty": {
			e: testDir + "/skins/stock.yaml",
		},
		"happy": {
			n: "fred-blee",
			e: testDir + "/skins/fred-blee.yaml",
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			assert.Equal(t, u.e, config.SkinFileFromName(u.n))
		})
	}
}
