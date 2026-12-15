// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"fmt"
	"testing"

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

	prev := &model.ClusterMeta{Context: "ctx", Cluster: "ctx", Cpu: 10, Mem: 50}
	cur := &model.ClusterMeta{Context: "ctx", Cluster: "ctx", K8sVer: "v1.30.1", BosunVer: "v0.50.0", Cpu: 20, Mem: 40}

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
