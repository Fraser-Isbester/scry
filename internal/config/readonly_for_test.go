// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/data"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

// saveContextRO writes the stored configuration of a context.
func saveContextRO(t *testing.T, ct string, ro *bool) {
	t.Helper()

	cl := "cl-1"
	ks := mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{ClusterName: &cl})
	api, err := ks.GetContext(ct)
	require.NoError(t, err)
	cfg := data.NewConfig(api)
	cfg.Context.ReadOnly = ro
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath(cl, ct), data.MainConfigFile)
	require.NoError(t, data.NewDir(config.AppContextsDir).Save(path, cfg))
}

func TestIsReadOnlyFor(t *testing.T) {
	yes, no := true, false

	uu := map[string]struct {
		global   bool
		cli      *config.Flags
		ctxRO    *bool
		other    string
		expected bool
	}{
		"global-off-ctx-unset": {other: "ct-1-2"},
		"global-on-ctx-unset":  {global: true, other: "ct-1-2", expected: true},
		"ctx-on-beats-global":  {ctxRO: &yes, other: "ct-1-2", expected: true},
		"ctx-off-beats-global": {global: true, ctxRO: &no, other: "ct-1-2"},
		"cli-readonly-wins":    {ctxRO: &no, cli: &config.Flags{ReadOnly: &yes}, other: "ct-1-2", expected: true},
		"cli-write-wins":       {global: true, ctxRO: &yes, cli: &config.Flags{Write: &yes}, other: "ct-1-2"},
		"blank-is-active":      {global: true, other: "", expected: true},
		"active-by-name":       {global: true, other: "ct-1-1", expected: true},
		"unknown-context":      {global: true, other: "nope", expected: true},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			cfg := mock.NewMockConfig(t)
			_, err := cfg.Bosun.ActivateContext("ct-1-1")
			require.NoError(t, err)
			cfg.Bosun.ReadOnly = u.global
			if u.ctxRO != nil {
				saveContextRO(t, "ct-1-2", u.ctxRO)
			}
			if u.cli != nil {
				cfg.Bosun.Override(u.cli)
			}

			assert.Equal(t, u.expected, cfg.IsReadOnlyFor(u.other))
		})
	}
}

func TestIsReadOnlyForDoesNotGenerate(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Bosun.ActivateContext("ct-1-1")
	require.NoError(t, err)

	assert.False(t, cfg.IsReadOnlyFor("ct-1-3"))
	assert.NoFileExists(t, filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-3"), data.MainConfigFile))
}

func TestIsReadOnlyForFailsClosedOnInvalidContextConfig(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Bosun.ActivateContext("ct-1-1")
	require.NoError(t, err)
	cfg.Bosun.ReadOnly = false

	// Write a per-context file with a wrong root key containing readOnly: true.
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte("legacy:\n  readOnly: true\n"), 0o600))

	assert.True(t, cfg.IsReadOnlyFor("ct-1-2"), "invalid context config must fail closed as read-only")
	_, err = cfg.Bosun.ActivateContext("ct-1-2")
	require.Error(t, err, "activating an invalid context config must return an error")
}

// A context selected at startup whose own configuration does not load may be
// read-only for all that is known: it must not follow the writable default.
func TestIsReadOnlyFailsClosedWhenTheActiveContextDoesNotLoad(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	cfg.Bosun.ReadOnly = false
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte("legacy:\n  readOnly: true\n"), 0o600))

	_, err := cfg.Bosun.ActivateContext("ct-1-2")
	require.Error(t, err)
	assert.True(t, cfg.IsReadOnly())
	assert.True(t, cfg.IsReadOnlyFor("ct-1-2"))
	assert.True(t, cfg.IsReadOnlyFor(""))

	// Back on a context that loads, its own setting counts again.
	_, err = cfg.Bosun.ActivateContext("ct-1-1")
	require.NoError(t, err)
	assert.False(t, cfg.IsReadOnly())

	// An explicit --write still wins, as it does over any setting.
	_, err = cfg.Bosun.ActivateContext("ct-1-2")
	require.Error(t, err)
	yes := true
	cfg.Bosun.Override(&config.Flags{Write: &yes})
	assert.False(t, cfg.IsReadOnly())
}

// While the main configuration does not load, nobody knows what it says of
// writes: a context that allows them does not settle it.
func TestIsReadOnlyFailsClosedWhenTheMainConfigDoesNotLoad(t *testing.T) {
	for name, content := range map[string]string{
		"old-root":  "legacy:\n  readOnly: true\n",
		"not-yaml":  "bosun: [\n",
		"undecoded": "bosun:\n  readOnly: [yes]\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := mock.NewMockConfig(t)
			no, yes := false, true
			saveContextRO(t, "ct-1-1", &no)
			saveContextRO(t, "ct-1-2", &no)
			_, err := cfg.Bosun.ActivateContext("ct-1-1")
			require.NoError(t, err)
			require.False(t, cfg.IsReadOnly())

			path := filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			require.Error(t, cfg.Load(path, true))
			assert.True(t, cfg.IsReadOnly())
			assert.True(t, cfg.IsReadOnlyFor("ct-1-1"))
			assert.True(t, cfg.IsReadOnlyFor("ct-1-2"))

			// Only an explicit --write beats it.
			cfg.Bosun.Override(&config.Flags{Write: &yes})
			assert.False(t, cfg.IsReadOnly())
			assert.False(t, cfg.IsReadOnlyFor("ct-1-2"))
			cfg.Bosun.Override(&config.Flags{ReadOnly: &yes})
			assert.True(t, cfg.IsReadOnlyFor("ct-1-2"))
		})
	}
}

// Once the main configuration is mended, the settings of the contexts count again.
func TestIsReadOnlyFollowsTheMainConfigOnceItLoads(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	no := false
	saveContextRO(t, "ct-1-2", &no)
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("legacy:\n  readOnly: true\n"), 0o600))
	require.Error(t, cfg.Load(path, true))
	require.True(t, cfg.IsReadOnlyFor("ct-1-2"))

	require.NoError(t, os.WriteFile(path, []byte("bosun:\n  readOnly: true\n"), 0o600))
	require.NoError(t, cfg.Load(path, true))
	assert.False(t, cfg.IsReadOnlyFor("ct-1-2"), "the context allows writes")
	assert.True(t, cfg.IsReadOnlyFor("ct-1-3"), "no setting of its own")
}

// A file that speaks of readOnly in a way that can't be taken means something
// by it: it is not one that leaves the matter open.
func TestIsReadOnlyFailsClosedOnAnUnusableReadOnly(t *testing.T) {
	for name, content := range map[string]string{
		"null":       "bosun:\n  readOnly: null\n",
		"blank":      "bosun:\n  readOnly:\n",
		"misspelled": "bosun:\n  readonly: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := mock.NewMockConfig(t)
			_, err := cfg.Bosun.ActivateContext("ct-1-1")
			require.NoError(t, err)
			path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			assert.True(t, cfg.IsReadOnlyFor("ct-1-2"), "of a context")
			assert.False(t, cfg.IsReadOnlyFor("ct-1-3"), "and only of that one")

			path = filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			require.Error(t, cfg.Load(path, true))
			assert.True(t, cfg.IsReadOnlyFor("ct-1-3"), "of the main configuration")
		})
	}
}

// Any other key that is not known is warned of and changes nothing.
func TestAnUnknownKeyDoesNotMakeAContextReadOnly(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Bosun.ActivateContext("ct-1-1")
	require.NoError(t, err)
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath("cl-1", "ct-1-2"), data.MainConfigFile)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte("bosun:\n  shrug: 1\n"), 0o600))

	assert.False(t, cfg.IsReadOnlyFor("ct-1-2"))
}

func TestIsReadOnlyFailsClosedWhenTheMainConfigCannotBeRead(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	no := false
	saveContextRO(t, "ct-1-2", &no)

	// A directory is there and can't be read as a file, whoever runs the test.
	require.Error(t, cfg.Load(t.TempDir(), true))
	assert.True(t, cfg.IsReadOnly())
	assert.True(t, cfg.IsReadOnlyFor("ct-1-2"))
}
