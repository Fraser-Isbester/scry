// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/stretchr/testify/assert"
)

func TestIdentity(t *testing.T) {
	styles := config.NewStyles()
	sec := styles.Bosun.Info.SectionColor.String()
	muted := styles.Bosun.Info.FgColor.String()
	errCol := styles.Frame().Status.ErrorColor.String()
	warnCol := styles.Frame().Status.PendingColor.String()
	okCol := styles.Frame().Status.NewColor.String()

	s := NewStatusIndicator(NewApp(mock.NewMockConfig(t), ""), styles)

	failedMembers := []model.FleetMember{
		{Name: "a", Health: fleet.Ready},
		{Name: "b", Health: fleet.Failed},
		{Name: "c", Health: fleet.Ready},
	}
	degradedMembers := []model.FleetMember{
		{Name: "a", Health: fleet.Ready},
		{Name: "b", Health: fleet.Degraded},
	}
	readyMembers := []model.FleetMember{
		{Name: "a", Health: fleet.Ready},
		{Name: "b", Health: fleet.Ready},
	}

	uu := map[string]struct {
		meta *model.ClusterMeta
		e    string
	}{
		"single": {
			meta: &model.ClusterMeta{Context: "ctx", Cluster: "cl", K8sVer: "v1.30.1"},
			e:    fmt.Sprintf("[%s::b]ctx[-::-][%s::]:cl[-::-] [%s::]v1.30.1[-::-]", sec, muted, muted),
		},
		"named-failed": {
			meta: &model.ClusterMeta{Context: "a", Fleet: &model.FleetMeta{Name: "prod", Members: failedMembers}},
			e:    fmt.Sprintf("[%s::b]prod[-::-] [%s::b](2/3)[-::-]", sec, errCol),
		},
		"adhoc-degraded": {
			meta: &model.ClusterMeta{Fleet: &model.FleetMeta{Members: degradedMembers}},
			e:    fmt.Sprintf("[%s::b]ad-hoc[-::-] [%s::b](1/2)[-::-]", sec, warnCol),
		},
		"named-ready": {
			meta: &model.ClusterMeta{Fleet: &model.FleetMeta{Name: "prod", Members: readyMembers}},
			e:    fmt.Sprintf("[%s::b]prod[-::-] [%s::b](2/2)[-::-]", sec, okCol),
		},
	}

	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			assert.Equal(t, u.e, s.identityText(u.meta))
		})
	}
}

func TestFormatBridgeBar(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	cfg.Bosun.ReadOnly = true
	styles := config.NewStyles()
	s := NewStatusIndicator(NewApp(cfg, ""), styles)

	prev := &model.ClusterMeta{Context: "ctx", Cluster: "ctx", Cpu: 10, Mem: 50, MetricsAvailable: true}
	cur := &model.ClusterMeta{Context: "ctx", Cluster: "ctx", K8sVer: "v1.30.1", BosunVer: "v0.50.0", Cpu: 20, Mem: 40, MetricsAvailable: true}

	got := s.formatBridgeBar(prev, cur)
	assert.Contains(t, got, "BOSUN")
	assert.Contains(t, got, "[RO]")
	assert.Contains(t, got, "v0.50.0")
	assert.Contains(t, got, "? help  ^e deck")
	// Verify prev.Mem (50 -> 40) uses down delta, not prev.Cpu (10 -> 40).
	assert.Contains(t, got, AsPercDelta(10, 20))
	assert.Contains(t, got, AsPercDelta(50, 40))

	// When metrics are unavailable, render quiet em-dash instead of panic red.
	noMetrics := &model.ClusterMeta{Context: "ctx", Cluster: "ctx"}
	gotNoMetrics := s.formatBridgeBar(nil, noMetrics)
	assert.Contains(t, gotNoMetrics, "cpu —  mem —")
	assert.NotContains(t, gotNoMetrics, "orangered")
}

func TestTelemetryQualifiers(t *testing.T) {
	styles := config.NewStyles()
	s := NewStatusIndicator(NewApp(mock.NewMockConfig(t), ""), styles)

	t.Run("zero-utilization-available", func(t *testing.T) {
		cur := &model.ClusterMeta{Context: "ctx", Cpu: 0, Mem: 0, MetricsAvailable: true}
		got := s.telemetryText(nil, cur)
		assert.Contains(t, got, "0%")
		assert.NotContains(t, got, "—")
	})

	t.Run("fleet-partial-and-stale", func(t *testing.T) {
		cur := &model.ClusterMeta{
			Cpu: 25,
			Mem: 40,
			Fleet: &model.FleetMeta{
				Members: []model.FleetMember{
					{Name: "a", Health: fleet.Ready},
					{Name: "b", Health: fleet.Ready},
					{Name: "c", Health: fleet.Ready},
				},
				Measured: 2,
				Late:     1,
			},
		}
		got := s.telemetryText(nil, cur)
		assert.Contains(t, got, "25%")
		assert.Contains(t, got, "40%")
		assert.Contains(t, got, "stale")
		assert.Contains(t, got, "(2/3)")
	})

	t.Run("single-custom-source-ok", func(t *testing.T) {
		cur := &model.ClusterMeta{
			Cpu:              15,
			Mem:              30,
			MetricsAvailable: true,
			Metrics: model.MetricsInfo{
				Kind:   "prometheus",
				Custom: true,
				State:  client.MetricsOK,
			},
		}
		got := s.telemetryText(nil, cur)
		assert.Contains(t, got, "15%")
		assert.Contains(t, got, "·prom")
	})

	t.Run("single-custom-source-failed", func(t *testing.T) {
		cur := &model.ClusterMeta{
			Metrics: model.MetricsInfo{
				Kind:   "prometheus",
				Custom: true,
				State:  client.MetricsFailed,
				Unread: true,
			},
		}
		got := s.telemetryText(nil, cur)
		assert.Contains(t, got, "cpu —  mem —")
		assert.Contains(t, got, "·prom")
	})
}
