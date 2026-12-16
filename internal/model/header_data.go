// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"time"

	"github.com/fraser-isbester/bosun/internal/fleet"
)

// labelStale is how a state that is out of date is told.
const labelStale = "stale"

// NodeCount is how many nodes a cluster has, and how many are ready.
type NodeCount struct {
	Ready, Total int
}

// NodeMeta tells what the nodes of a cluster, or of the clusters of a fleet,
// add up to. Clusters that could not be read are not in it: look at Reporting
// before telling the figure, and say so when it is short of Clusters.
type NodeMeta struct {
	Ready, Total int
	// Reporting is the number of clusters whose nodes are in the sums, Clusters
	// the number there could have been.
	Reporting, Clusters int
	// Late is how many of the reporting clusters did not answer the last time
	// they were asked: their figures are from before.
	Late int
}

// Known tells if there is a figure at all. A cluster that is still filling its
// cache, or that can't be reached, has none: it is not a cluster of no nodes.
func (n NodeMeta) Known() bool { return n.Reporting > 0 }

// InboundState tells how to read the rate of changes coming in.
type InboundState int

const (
	// InboundQuiet: nothing is changing, and every cluster watched is reachable.
	InboundQuiet InboundState = iota
	// InboundLive: changes are coming in.
	InboundLive
	// InboundStale: nothing came in, and some cluster is not reachable: the
	// silence may be theirs.
	InboundStale
)

// String names the state as the header shows it.
func (s InboundState) String() string {
	switch s {
	case InboundLive:
		return "live"
	case InboundStale:
		return labelStale
	default:
		return "quiet"
	}
}

// inboundWindow is how far back the rate of changes looks. It outlasts the
// refresh period, so that no change falls between two readings.
const inboundWindow = 20 * time.Second

// InboundMeta is the rate of changes the informers of Bosun see, summed over
// the clusters it watches.
type InboundMeta struct {
	// Changes is the number of changes in Window.
	Changes uint64
	Window  time.Duration
	State   InboundState
}

// PerSec is the rate in changes per second.
func (i InboundMeta) PerSec() float64 {
	if i.Window <= 0 {
		return 0
	}

	return float64(i.Changes) / i.Window.Seconds()
}

// newInbound reads the changes of the window and the state they and the
// reachability of the clusters tell. reachable is true if every cluster
// watched can be reached, which is not told by silence.
func newInbound(changes uint64, reachable bool) InboundMeta {
	i := InboundMeta{Changes: changes, Window: inboundWindow}
	switch {
	case changes > 0:
		i.State = InboundLive
	case reachable:
		i.State = InboundQuiet
	default:
		i.State = InboundStale
	}

	return i
}

// Counts tells how many members are in each state of connection.
func (f *FleetMeta) Counts() fleet.HealthSummary {
	s := fleet.HealthSummary{Total: len(f.Members)}
	for i := range f.Members {
		switch f.Members[i].Health {
		case fleet.Connecting:
			s.Connecting++
		case fleet.Syncing:
			s.Syncing++
		case fleet.Live:
			s.Live++
		case fleet.Stale:
			s.Stale++
		case fleet.Offline:
			s.Offline++
		}
	}

	return s
}

// State tells the state of connection of a member, false if it is not one.
func (f *FleetMeta) State(name string) (fleet.Health, bool) {
	for i := range f.Members {
		if f.Members[i].Name == name {
			return f.Members[i].Health, true
		}
	}

	return fleet.Connecting, false
}
