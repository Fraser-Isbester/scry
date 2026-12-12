// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/adrg/xdg"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	require.NoError(t, os.Chmod(path, mode))
}

// snapshot lists every entry under dir with its mode and content hash.
func snapshot(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	require.NoError(t, filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		require.NoError(t, err)
		info, err := os.Lstat(p)
		require.NoError(t, err)
		line := p + " " + info.Mode().String()
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p) //nolint:gosec // the test reads the files it created
			require.NoError(t, err)
			line += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		out = append(out, line)

		return nil
	}))
	sort.Strings(out)

	return out
}

func TestCopyLegacyDirsFrom(t *testing.T) {
	uu := map[string]struct {
		legacy   map[string]string
		existing map[string]string
		link     bool
		want     map[string]string
		absent   []string
	}{
		"copies when new is absent": {
			legacy: map[string]string{
				"config.yaml":              "k9s: {}",
				"skins/dark.yaml":          "skin",
				"screen-dumps/x/dump.yaml": "dump",
				"k9s.log":                  "log",
				"nested/other.log":         "log",
			},
			want: map[string]string{"config.yaml": "k9s: {}", "skins/dark.yaml": "skin"},
			absent: []string{
				"screen-dumps", "k9s.log", "nested/other.log",
			},
		},
		"does nothing when new has a config": {
			legacy:   map[string]string{"config.yaml": "old", "hotkeys.yaml": "old"},
			existing: map[string]string{"config.yaml": "new"},
			want:     map[string]string{"config.yaml": "new"},
			absent:   []string{"hotkeys.yaml"},
		},
		"never overwrites an existing file": {
			legacy:   map[string]string{"config.yaml": "old", "aliases.yaml": "old"},
			existing: map[string]string{"aliases.yaml": "new"},
			want:     map[string]string{"config.yaml": "old", "aliases.yaml": "new"},
		},
		"skips symlinks": {
			legacy: map[string]string{"config.yaml": "old"},
			link:   true,
			want:   map[string]string{"config.yaml": "old"},
			absent: []string{"link.yaml", "linkdir"},
		},
		"no legacy dir": {
			absent: []string{"config.yaml"},
		},
	}

	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			cfgHome, dataHome := t.TempDir(), t.TempDir()
			oldDir, newDir := filepath.Join(cfgHome, "k9s"), filepath.Join(cfgHome, AppName)
			for name, c := range u.legacy {
				write(t, filepath.Join(oldDir, name), c, 0o600)
			}
			for name, c := range u.existing {
				write(t, filepath.Join(newDir, name), c, 0o644)
			}
			if u.link {
				outside := t.TempDir()
				write(t, filepath.Join(outside, "secret.yaml"), "secret", 0o600)
				require.NoError(t, os.Symlink(filepath.Join(outside, "secret.yaml"), filepath.Join(oldDir, "link.yaml")))
				require.NoError(t, os.Symlink(outside, filepath.Join(oldDir, "linkdir")))
			}
			before := snapshot(t, cfgHome)
			oldBefore := []string(nil)
			if _, err := os.Lstat(oldDir); err == nil {
				oldBefore = snapshot(t, oldDir)
			}

			copyLegacyDirsFrom(cfgHome, dataHome)

			for name, c := range u.want {
				b, err := os.ReadFile(filepath.Join(newDir, name))
				require.NoError(t, err, name)
				assert.Equal(t, c, string(b), name)
			}
			for _, name := range u.absent {
				_, err := os.Lstat(filepath.Join(newDir, name))
				require.ErrorIs(t, err, fs.ErrNotExist, name)
			}
			if oldBefore != nil {
				assert.Equal(t, oldBefore, snapshot(t, oldDir), "legacy dir changed")
			}
			if u.legacy == nil {
				assert.Equal(t, before, snapshot(t, cfgHome))
			}
		})
	}
}

func TestCopyLegacyTreePreservesModes(t *testing.T) {
	cfgHome := t.TempDir()
	write(t, filepath.Join(cfgHome, "k9s", "config.yaml"), "a", 0o600)
	write(t, filepath.Join(cfgHome, "k9s", "run.sh"), "b", 0o755)

	copyLegacyDirsFrom(cfgHome, t.TempDir())

	for name, mode := range map[string]fs.FileMode{"config.yaml": 0o600, "run.sh": 0o755} {
		fi, err := os.Stat(filepath.Join(cfgHome, AppName, name))
		require.NoError(t, err)
		assert.Equal(t, mode, fi.Mode().Perm(), name)
	}
}

func TestCopyLegacyDirsFromData(t *testing.T) {
	dataHome := t.TempDir()
	write(t, filepath.Join(dataHome, "k9s", "clusters", "c1", "ctx", "config.yaml"), "ctx", 0o600)

	copyLegacyDirsFrom(t.TempDir(), dataHome)

	b, err := os.ReadFile(filepath.Join(dataHome, AppName, "clusters", "c1", "ctx", "config.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "ctx", string(b))
}

func TestCopyLegacyDirsSkippedWithEnvConfigDir(t *testing.T) {
	cfgHome := t.TempDir()
	write(t, filepath.Join(cfgHome, "k9s", "config.yaml"), "old", 0o600)
	orig := xdg.ConfigHome
	xdg.ConfigHome = cfgHome
	t.Cleanup(func() { xdg.ConfigHome = orig })

	t.Setenv(EnvConfigDir, t.TempDir())
	copyLegacyDirs()

	_, err := os.Lstat(filepath.Join(cfgHome, AppName))
	assert.ErrorIs(t, err, fs.ErrNotExist)
}
