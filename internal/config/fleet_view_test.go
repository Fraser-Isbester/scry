// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package config_test

import (
	"os"
	"testing"

	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestFleetViewDefaults(t *testing.T) {
	k := new(config.Scry)
	assert.True(t, k.FleetGrouped(), "grouped unless told otherwise")
	assert.Empty(t, k.FleetUngrouped())

	k.FleetView = &config.FleetView{}
	assert.True(t, k.FleetGrouped())

	off := false
	k.FleetView = &config.FleetView{Grouped: &off, Ungrouped: []string{"configmaps"}}
	assert.False(t, k.FleetGrouped())
	assert.Equal(t, []string{"configmaps"}, k.FleetUngrouped())

	other := new(config.Scry)
	other.Merge(k)
	assert.False(t, other.FleetGrouped())
	assert.Equal(t, []string{"configmaps"}, other.FleetUngrouped())
}

func TestFleetViewFromYAML(t *testing.T) {
	var cfg config.Config
	require.NoError(t, yaml.Unmarshal([]byte("scry:\n  fleetView:\n    grouped: false\n    ungrouped: [secrets]\n"), &cfg))

	assert.False(t, cfg.Scry.FleetGrouped())
	assert.Equal(t, []string{"secrets"}, cfg.Scry.FleetUngrouped())

	var blank config.Config
	require.NoError(t, yaml.Unmarshal([]byte("scry:\n  refreshRate: 2\n"), &blank))
	assert.True(t, blank.Scry.FleetGrouped())
}

func TestSetFleetGroupedPersists(t *testing.T) {
	path := useConfigFile(t)
	cfg := mock.NewMockConfig(t)

	require.NoError(t, cfg.SetFleetGrouped(false))
	assert.False(t, cfg.Scry.FleetGrouped())
	bb, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(bb), "fleetView:")
	assert.Contains(t, string(bb), "grouped: false")

	require.NoError(t, cfg.SetFleetGrouped(true))
	assert.True(t, cfg.Scry.FleetGrouped())
	bb, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(bb), "grouped: true")
}
