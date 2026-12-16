// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func nodes(ready, total int) func(context.Context) (NodeCount, error) {
	return func(context.Context) (NodeCount, error) { return NodeCount{Ready: ready, Total: total}, nil }
}

func TestFleetMetaCounts(t *testing.T) {
	f := &FleetMeta{Members: []FleetMember{
		{Name: "a", Health: fleet.Live}, {Name: "b", Health: fleet.Live},
		{Name: "c", Health: fleet.Syncing}, {Name: "d", Health: fleet.Stale},
		{Name: "e", Health: fleet.Offline}, {Name: "f", Health: fleet.Offline}, {Name: "g", Health: fleet.Connecting},
	}}

	assert.Equal(t, fleet.HealthSummary{Total: 7, Connecting: 1, Syncing: 1, Live: 2, Stale: 1, Offline: 2}, f.Counts())
	h, ok := f.State("d")
	assert.True(t, ok)
	assert.Equal(t, fleet.Stale, h)
	_, ok = f.State("zzz")
	assert.False(t, ok)
}

func TestFleetMetaNodesNeedNoUsage(t *testing.T) {
	c := newFleetInfo(time.Second)
	failing := func(context.Context) (client.ClusterMetrics, error) {
		return client.ClusterMetrics{}, errors.New("no metrics")
	}

	meta := c.fleetMeta(&FleetView{Members: []FleetRef{
		{Name: "nosource", Health: fleet.Live, Nodes: nodes(3, 4), Version: ver("v1")},
		{Name: "broken", Health: fleet.Live, Nodes: nodes(5, 5), Load: failing, Version: ver("v1")},
		{Name: "off", Health: fleet.Offline, Nodes: nodes(100, 100)},
		{Name: "filling", Health: fleet.Live, Version: ver("v1"), Nodes: func(context.Context) (NodeCount, error) { return NodeCount{}, ErrNodesPending }},
		{Name: "syncing", Health: fleet.Syncing, Nodes: nodes(9, 9)},
	}})

	assert.Equal(t, NodeMeta{Ready: 8, Total: 9, Reporting: 2, Clusters: 5}, meta.Nodes)
	assert.True(t, meta.Nodes.Known())
}

func TestFleetMetaNothingKnownIsNotZero(t *testing.T) {
	c := newFleetInfo(time.Second)
	pending := func(context.Context) (NodeCount, error) { return NodeCount{}, ErrNodesPending }

	meta := c.fleetMeta(&FleetView{Members: []FleetRef{
		{Name: "a", Health: fleet.Live, Nodes: pending, Version: ver("v1")},
		{Name: "b", Health: fleet.Offline},
	}})

	assert.False(t, meta.Nodes.Known())
	assert.Equal(t, 2, meta.Nodes.Clusters)
}

func TestFleetMetaUnreachableClusterIsNotKept(t *testing.T) {
	c := newFleetInfo(time.Second)
	view := func(h fleet.Health) *FleetView {
		return &FleetView{Members: []FleetRef{
			{Name: "a", Health: fleet.Live, Nodes: nodes(2, 2), Version: ver("v1")},
			{Name: "b", Health: h, Nodes: nodes(10, 12), Version: ver("v1")},
		}}
	}
	require.Equal(t, NodeMeta{Ready: 12, Total: 14, Reporting: 2, Clusters: 2}, c.fleetMeta(view(fleet.Live)).Nodes)

	assert.Equal(t, NodeMeta{Ready: 2, Total: 2, Reporting: 1, Clusters: 2}, c.fleetMeta(view(fleet.Offline)).Nodes, "its old count is not current")
	assert.Equal(t, NodeMeta{Ready: 12, Total: 14, Reporting: 2, Clusters: 2}, c.fleetMeta(view(fleet.Live)).Nodes, "it counts again once back")
}

func TestFleetMetaStaleClusterIsNotInTheNodeCount(t *testing.T) {
	c := newFleetInfo(time.Second)
	view := func(h fleet.Health) *FleetView {
		return &FleetView{Members: []FleetRef{
			{Name: "a", Health: fleet.Live, Nodes: nodes(2, 2), Version: ver("v1")},
			{Name: "b", Health: h, Nodes: nodes(10, 12), Version: ver("v1")},
		}}
	}
	require.Equal(t, 2, c.fleetMeta(view(fleet.Live)).Nodes.Reporting)

	assert.Equal(t, NodeMeta{Ready: 2, Total: 2, Reporting: 1, Clusters: 2}, c.fleetMeta(view(fleet.Stale)).Nodes,
		"a frozen cache is not the count, and the figure says it is short")
}

func TestFleetMetaNodesOfAClusterThatBecomesPending(t *testing.T) {
	c := newFleetInfo(time.Second)
	var filling bool
	read := func(context.Context) (NodeCount, error) {
		if filling {
			return NodeCount{}, ErrNodesPending
		}
		return NodeCount{Ready: 1, Total: 1}, nil
	}
	v := &FleetView{Members: []FleetRef{{Name: "a", Health: fleet.Live, Nodes: read, Version: ver("v1")}}}
	require.True(t, c.fleetMeta(v).Nodes.Known())

	filling = true

	assert.False(t, c.fleetMeta(v).Nodes.Known(), "a cache that is filling again is not known, nor the old count")
}

func TestFleetMetaSlowNodesStayLate(t *testing.T) {
	c := newFleetInfo(100 * time.Millisecond)
	var hang bool
	read := func(ctx context.Context) (NodeCount, error) {
		if hang {
			<-ctx.Done()
			return NodeCount{}, ctx.Err()
		}
		return NodeCount{Ready: 2, Total: 3}, nil
	}
	v := &FleetView{Members: []FleetRef{{Name: "a", Health: fleet.Live, Nodes: read, Version: ver("v1")}}}
	require.Equal(t, 0, c.fleetMeta(v).Nodes.Late)

	hang = true
	n := c.fleetMeta(v).Nodes

	assert.Equal(t, 3, n.Total, "an answer that did not come tells nothing")
	assert.Equal(t, 1, n.Late)
}

func TestDeltasNoticeHeaderData(t *testing.T) {
	base := func() *ClusterMeta {
		m := NewClusterMeta()
		m.Fleet = &FleetMeta{Name: "p", Members: []FleetMember{{Name: "a", Health: fleet.Live}}}
		return m
	}
	for name, change := range map[string]func(*ClusterMeta){
		"state":        func(m *ClusterMeta) { m.State = fleet.Stale },
		"nodes":        func(m *ClusterMeta) { m.Nodes.Total++ },
		"inbound":      func(m *ClusterMeta) { m.Inbound.Changes++ },
		"fleet nodes":  func(m *ClusterMeta) { m.Fleet.Nodes.Ready++ },
		"fleet inb":    func(m *ClusterMeta) { m.Fleet.Inbound.State = InboundStale },
		"fleet member": func(m *ClusterMeta) { m.Fleet.Members[0].Health = fleet.Offline },
		"measured":     func(m *ClusterMeta) { m.Fleet.Measured = 3 },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := base(), base()
			assert.False(t, a.Deltas(b))
			change(b)
			assert.True(t, a.Deltas(b))
		})
	}
}

func TestInboundState(t *testing.T) {
	assert.Equal(t, InboundLive, newInbound(5, true).State)
	assert.Equal(t, InboundLive, newInbound(5, false).State, "changes are changes")
	assert.Equal(t, InboundQuiet, newInbound(0, true).State)
	assert.Equal(t, InboundStale, newInbound(0, false).State, "silence of an unreachable cluster is not calm")
	assert.InDelta(t, 2.0, newInbound(40, true).PerSec(), 0.001)
	assert.Equal(t, "quiet", InboundQuiet.String())
}

func TestFleetInbound(t *testing.T) {
	changes := func(n uint64) func(time.Duration) uint64 { return func(time.Duration) uint64 { return n } }
	live := func(n uint64) FleetRef { return FleetRef{Health: fleet.Live, Changes: changes(n)} }

	got := fleetInbound(&FleetView{Members: []FleetRef{live(10), live(30)}})
	assert.Equal(t, uint64(40), got.Changes)
	assert.Equal(t, InboundLive, got.State)

	assert.Equal(t, InboundQuiet, fleetInbound(&FleetView{Members: []FleetRef{live(0), live(0)}}).State)
	assert.Equal(t, InboundStale, fleetInbound(&FleetView{Members: []FleetRef{live(0), {Health: fleet.Offline}}}).State)
	assert.Equal(t, InboundStale, fleetInbound(&FleetView{Members: []FleetRef{live(0), {Health: fleet.Syncing, Changes: changes(0)}}}).State, "still filling is not calm")
	assert.Equal(t, InboundStale, fleetInbound(&FleetView{}).State, "no clusters, no calm")

	off := fleetInbound(&FleetView{Members: []FleetRef{live(1), {Health: fleet.Offline, Changes: changes(99)}}})
	assert.Equal(t, uint64(1), off.Changes, "an unreachable cluster's old count is not current")
}

func TestFleetState(t *testing.T) {
	m := func(hh ...fleet.Health) *FleetMeta {
		f := &FleetMeta{}
		for i, h := range hh {
			f.Members = append(f.Members, FleetMember{Name: fmt.Sprint(i), Health: h})
		}
		return f
	}
	assert.Equal(t, fleet.Live, fleetState(m(fleet.Live, fleet.Live)))
	assert.Equal(t, fleet.Stale, fleetState(m(fleet.Live, fleet.Offline)))
	assert.Equal(t, fleet.Offline, fleetState(m(fleet.Offline, fleet.Offline)))
	assert.Equal(t, fleet.Syncing, fleetState(m(fleet.Live, fleet.Syncing)))
	assert.Equal(t, fleet.Connecting, fleetState(m(fleet.Connecting)))
}

type metaTap struct{ last *ClusterMeta }

func (m *metaTap) ClusterInfoChanged(_, cur *ClusterMeta) { m.last = cur }
func (m *metaTap) ClusterInfoUpdated(cur *ClusterMeta)    { m.last = cur }

func TestRefreshTellsHeaderData(t *testing.T) {
	c := newFleetInfo(time.Second)
	var tap metaTap
	c.AddListener(&tap)
	c.data = NewClusterMeta()
	usage := func(used int64) func(context.Context) (client.ClusterMetrics, error) {
		return func(context.Context) (client.ClusterMetrics, error) {
			return client.ClusterMetrics{UsedCPU: used, AllocCPU: 100, UsedMEM: used, AllocMEM: 100}, nil
		}
	}
	var gone bool
	view := &FleetView{Name: "prod"}
	c.SetFleetSource(func() *FleetView {
		view.Members = []FleetRef{
			{Name: "a", Health: fleet.Live, Version: ver("v1"), Nodes: nodes(2, 3), Load: usage(40), Changes: func(time.Duration) uint64 { return 20 }},
			{Name: "b", Health: fleet.Live, Version: ver("v1"), Nodes: nodes(1, 1)},
		}
		if gone {
			view.Members[1].Health = fleet.Offline
		}
		return view
	})

	c.refresh()
	c.refresh()

	got := tap.last
	assert.Equal(t, fleet.Live, got.State)
	assert.Equal(t, NodeMeta{Ready: 3, Total: 4, Reporting: 2, Clusters: 2}, got.Nodes, "b has no usage source and is counted")
	assert.Equal(t, InboundLive, got.Inbound.State)

	gone = true
	c.refresh()
	got = tap.last
	assert.Equal(t, fleet.Stale, got.State)
	assert.Equal(t, 1, got.Nodes.Reporting)

	view.Name = "other"
	c.refresh()
}

func TestRefreshWithoutConnectionTellsOffline(t *testing.T) {
	c := &ClusterInfo{}
	var tap metaTap
	c.AddListener(&tap)
	c.data = NewClusterMeta()

	c.refresh()
	c.refresh()

	assert.Equal(t, fleet.Offline, tap.last.State)
	assert.False(t, tap.last.Nodes.Known())
	assert.Equal(t, InboundStale, tap.last.Inbound.State)
}

func TestAClusterWhoseCacheFillsIsSyncingNotLive(t *testing.T) {
	assert.Equal(t, fleet.Syncing, stateWithNodes(ErrNodesPending))
	assert.Equal(t, fleet.Syncing, stateWithNodes(fmt.Errorf("nodes: %w", ErrNodesPending)))
	assert.Equal(t, fleet.Live, stateWithNodes(nil))
	assert.Equal(t, fleet.Live, stateWithNodes(errors.New("forbidden")), "a denied listing is not a cache filling")
}

func TestNodesFillingUntilEveryClusterHasListedThem(t *testing.T) {
	c := newFleetInfo(time.Second)
	assert.False(t, c.NodesFilling())
	pending := true
	v := &FleetView{Name: "p", Members: []FleetRef{
		{Name: "a", Health: fleet.Live, Version: ver("v1"), Nodes: nodes(1, 1)},
		{Name: "b", Health: fleet.Live, Version: ver("v1"), Nodes: func(context.Context) (NodeCount, error) {
			if pending {
				return NodeCount{}, ErrNodesPending
			}
			return NodeCount{Ready: 1, Total: 1}, nil
		}},
	}}

	assert.Equal(t, 1, c.fleetMeta(v).Nodes.Reporting)
	assert.True(t, c.NodesFilling())

	pending = false
	assert.Equal(t, 2, c.fleetMeta(v).Nodes.Reporting)
	assert.False(t, c.NodesFilling())

	pending = true
	c.fleetMeta(v)
	v.Members = v.Members[:1]
	c.fleetMeta(v)
	assert.False(t, c.NodesFilling(), "a member that left is not waited for")
}
