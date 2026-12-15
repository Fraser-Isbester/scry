// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"os"
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestFleetViewDefaults(t *testing.T) {
	k := new(config.Bosun)
	assert.True(t, k.FleetGrouped(), "grouped unless told otherwise")
	assert.Empty(t, k.FleetUngrouped())

	k.FleetView = &config.FleetView{}
	assert.True(t, k.FleetGrouped())

	off := false
	k.FleetView = &config.FleetView{Grouped: &off, Ungrouped: []string{"configmaps"}}
	assert.False(t, k.FleetGrouped())
	assert.Equal(t, []string{"configmaps"}, k.FleetUngrouped())

	other := new(config.Bosun)
	other.Merge(k)
	assert.False(t, other.FleetGrouped())
	assert.Equal(t, []string{"configmaps"}, other.FleetUngrouped())
}

func TestFleetViewFromYAML(t *testing.T) {
	var cfg config.Config
	require.NoError(t, yaml.Unmarshal([]byte("bosun:\n  fleetView:\n    grouped: false\n    ungrouped: [secrets]\n"), &cfg))

	assert.False(t, cfg.Bosun.FleetGrouped())
	assert.Equal(t, []string{"secrets"}, cfg.Bosun.FleetUngrouped())

	var blank config.Config
	require.NoError(t, yaml.Unmarshal([]byte("bosun:\n  refreshRate: 2\n"), &blank))
	assert.True(t, blank.Bosun.FleetGrouped())
}

func TestSetFleetGroupedPersists(t *testing.T) {
	path := useConfigFile(t)
	cfg := mock.NewMockConfig(t)

	require.NoError(t, cfg.SetFleetGrouped(false))
	assert.False(t, cfg.Bosun.FleetGrouped())
	bb, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(bb), "fleetView:")
	assert.Contains(t, string(bb), "grouped: false")

	require.NoError(t, cfg.SetFleetGrouped(true))
	assert.True(t, cfg.Bosun.FleetGrouped())
	bb, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(bb), "grouped: true")
}
