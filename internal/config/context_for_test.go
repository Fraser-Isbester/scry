// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"path/filepath"
	"testing"

	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/config/data"
	"github.com/fraser-isbester/scry/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

func TestContextFor(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	active, err := cfg.Scry.ActivateContext("ct-1-1")
	require.NoError(t, err)

	cl := "cl-1"
	ks := mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{ClusterName: &cl})
	api, err := ks.GetContext("ct-1-2")
	require.NoError(t, err)
	stored := data.NewConfig(api)
	stored.Context.FeatureGates.NodeShell = true
	path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath(cl, "ct-1-2"), data.MainConfigFile)
	require.NoError(t, data.NewDir(config.AppContextsDir).Save(path, stored))

	ct, err := cfg.Scry.ContextFor("ct-1-2")
	require.NoError(t, err)
	assert.True(t, ct.FeatureGates.NodeShell, "the stored configuration of another context")
	assert.Equal(t, "ct-1-1", cfg.Scry.ActiveContextName(), "it stays inactive")

	got, err := cfg.Scry.ContextFor("ct-1-1")
	require.NoError(t, err)
	assert.Same(t, active, got)
	got, err = cfg.Scry.ContextFor("")
	require.NoError(t, err)
	assert.Same(t, active, got, "blank is the active context")

	ct, err = cfg.Scry.ContextFor("ct-1-3")
	require.NoError(t, err)
	assert.NotNil(t, ct, "no configuration yet means defaults")
	assert.NoFileExists(t, filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath(cl, "ct-1-3"), data.MainConfigFile))

	_, err = cfg.Scry.ContextFor("nope")
	require.Error(t, err)
}

func TestContextNamespace(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	_, err := cfg.Scry.ActivateContext("ct-1-2")
	require.NoError(t, err)

	cl := "cl-1"
	ks := mock.NewMockKubeSettings(&genericclioptions.ConfigFlags{ClusterName: &cl})
	save := func(ctx, ns string) {
		api, e := ks.GetContext(ctx)
		require.NoError(t, e)
		stored := data.NewConfig(api)
		stored.Context.Namespace.Active = ns
		path := filepath.Join(config.AppContextsDir, data.SanitizeContextSubpath(cl, ctx), data.MainConfigFile)
		require.NoError(t, data.NewDir(config.AppContextsDir).Save(path, stored))
	}

	ns, err := cfg.Scry.ContextNamespace("ct-1-1")
	require.NoError(t, err)
	assert.Equal(t, "default", ns, "nothing saved yet")

	save("ct-1-1", "all")
	ns, err = cfg.Scry.ContextNamespace("ct-1-1")
	require.NoError(t, err)
	assert.Equal(t, "all", ns, "the saved one")

	save("ct-1-3", "shop")
	ns, err = cfg.Scry.ContextNamespace("ct-1-3")
	require.NoError(t, err)
	assert.Equal(t, "default", ns, "the kubeconfig's wins")

	ns, err = cfg.Scry.ContextNamespace("ct-1-2")
	require.NoError(t, err)
	assert.Equal(t, "ns-2", ns, "the active one")
	assert.Equal(t, "ct-1-2", cfg.Scry.ActiveContextName(), "it stays active")

	_, err = cfg.Scry.ContextNamespace("nope")
	require.Error(t, err)
}
