// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package json_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fraser-isbester/bosun/internal/config/json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidatePluginSnippet(t *testing.T) {
	plugPath := "testdata/plugins/snippet.yaml"
	bb, err := os.ReadFile(plugPath)
	require.NoError(t, err)

	p := json.NewValidator()
	require.NoError(t, p.Validate(json.PluginSchema, bb), plugPath)
}

func TestValidatePlugins(t *testing.T) {
	uu := map[string]struct {
		path, schema string
		err          string
	}{
		"cool": {
			path:   "testdata/plugins/cool.yaml",
			schema: json.PluginsSchema,
		},
		"toast": {
			path:   "testdata/plugins/toast.yaml",
			schema: json.PluginsSchema,
			err:    "scopes is required\nshortCut is required",
		},
		"cool-snippet": {
			path:   "testdata/plugins/snippet.yaml",
			schema: json.PluginSchema,
		},
		"cool-snippets": {
			path:   "testdata/plugins/snippets.yaml",
			schema: json.PluginMultiSchema,
		},
	}

	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.path)
			require.NoError(t, err)
			v := json.NewValidator()
			if err := v.Validate(u.schema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidatePluginDir(t *testing.T) {
	plugDir := "../../../plugins"
	ee, err := os.ReadDir(plugDir)
	require.NoError(t, err)
	for _, e := range ee {
		if e.IsDir() {
			continue
		}
		ext := filepath.Ext(e.Name())
		if ext == ".md" {
			continue
		}
		assert.Equal(t, ".yaml", ext, "expected yaml file: %q", e.Name())
		assert.NotContains(t, "_", e.Name(), "underscore in: %q", e.Name())
		bb, err := os.ReadFile(filepath.Join(plugDir, e.Name()))
		require.NoError(t, err)

		p := json.NewValidator()
		require.NoError(t, p.Validate(json.PluginsSchema, bb), e.Name())
	}
}

func TestValidateSkinDir(t *testing.T) {
	skinDir := "../../../skins"
	ee, err := os.ReadDir(skinDir)
	require.NoError(t, err)
	p := json.NewValidator()
	for _, e := range ee {
		if e.IsDir() {
			continue
		}
		ext := filepath.Ext(e.Name())
		assert.Equal(t, ".yaml", ext, "expected yaml file: %q", e.Name())
		assert.NotContains(t, "_", e.Name(), "underscore in: %q", e.Name())
		bb, err := os.ReadFile(filepath.Join(skinDir, e.Name()))
		require.NoError(t, err)
		require.NoError(t, p.Validate(json.SkinSchema, bb), e.Name())
	}
}

func TestValidateSkin(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/skins/cool.yaml",
		},
		"toast": {
			f:   "testdata/skins/toast.yaml",
			err: `Additional property bodys is not allowed`,
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			if err := v.Validate(json.SkinSchema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidateBosun(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/bosun/cool.yaml",
		},
		"toast": {
			f:   "testdata/bosun/toast.yaml",
			err: `Additional property shellPods is not allowed`,
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			if err := v.Validate(json.BosunSchema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidateBosunFleets(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/bosun/fleets.yaml",
		},
		"no-contexts": {
			f:   "testdata/bosun/fleets_no_contexts.yaml",
			err: "contexts is required",
		},
		"empty-contexts": {
			f:   "testdata/bosun/fleets_empty_contexts.yaml",
			err: "Array must have at least 1 items",
		},
		"dup-contexts": {
			f:   "testdata/bosun/fleets_dup_contexts.yaml",
			err: "must be unique",
		},
		"blank-context": {
			f:   "testdata/bosun/fleets_blank_context.yaml",
			err: "String length must be greater than or equal to 1",
		},
		"empty-name": {
			f:   "testdata/bosun/fleets_empty_name.yaml",
			err: "String length must be greater than or equal to 1",
		},
		"bad-alias": {
			f:   "testdata/bosun/fleets_bad_alias.yaml",
			err: "Invalid type. Expected: string, given: integer",
		},
		"bad-colors": {
			f:   "testdata/bosun/fleets_bad_colors.yaml",
			err: "Invalid type. Expected: object, given: array",
		},
		"extra-key": {
			f:   "testdata/bosun/fleets_extra_key.yaml",
			err: "Additional property members is not allowed",
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			err = v.Validate(json.BosunSchema, bb)
			if u.err == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), u.err)
		})
	}
}

func TestValidateContext(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/context/cool.yaml",
		},
		"toast": {
			f: "testdata/context/toast.yaml",
			err: `Additional property fred is not allowed
Additional property namespaces is not allowed`,
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			if err := v.Validate(json.ContextSchema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidateAliases(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/aliases/cool.yaml",
		},
		"toast": {
			f: "testdata/aliases/toast.yaml",
			err: `Additional property alias is not allowed
aliases is required`,
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			if err := v.Validate(json.AliasesSchema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidateViews(t *testing.T) {
	uu := map[string]struct {
		f   string
		err string
	}{
		"happy": {
			f: "testdata/views/cool.yaml",
		},
		"toast": {
			f: "testdata/views/toast.yaml",
			err: `Additional property cols is not allowed
Additional property sortCol is not allowed
Invalid type. Expected: object, given: null
columns is required`,
		},
	}

	v := json.NewValidator()
	for k := range uu {
		u := uu[k]
		t.Run(k, func(t *testing.T) {
			bb, err := os.ReadFile(u.f)
			require.NoError(t, err)
			if err := v.Validate(json.ViewsSchema, bb); err != nil {
				assert.Equal(t, u.err, err.Error())
			}
		})
	}
}

func TestValidateSkinStatusAddColorType(t *testing.T) {
	bb := []byte("bosun:\n  frame:\n    status:\n      addColor: 1\n")

	err := json.NewValidator().Validate(json.SkinSchema, bb)
	require.Error(t, err)
	assert.Equal(t, "Invalid type. Expected: string, given: integer", err.Error())
}

func TestValidateSkinViewsTypes(t *testing.T) {
	uu := map[string]string{
		"table":  "bosun:\n  views:\n    table:\n      fgColor: 1\n",
		"header": "bosun:\n  views:\n    table:\n      header:\n        sorterColor: 1\n",
		"xray":   "bosun:\n  views:\n    xray:\n      cursorColor: 1\n",
		"yaml":   "bosun:\n  views:\n    yaml:\n      keyColor: 1\n",
		"logs":   "bosun:\n  views:\n    logs:\n      indicator:\n        toggleOnColor: 1\n",
	}

	for k, raw := range uu {
		t.Run(k, func(t *testing.T) {
			err := json.NewValidator().Validate(json.SkinSchema, []byte(raw))
			require.Error(t, err)
			assert.Equal(t, "Invalid type. Expected: string, given: integer", err.Error())
		})
	}
}
