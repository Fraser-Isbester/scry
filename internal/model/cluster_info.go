// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/gpu"
	"github.com/fraser-isbester/bosun/internal/slogs"
	"k8s.io/apimachinery/pkg/util/cache"
)

const (
	// fleetFetchTimeout bounds how long a refresh waits on the members of a fleet.
	fleetFetchTimeout = 2 * time.Second
	// fleetFetchers is the number of members queried at once. Every member is
	// another cluster: the calls share no server. With 4, 120 clusters of
	// realistic latency were covered 13 at a time and took 9 rounds to be
	// covered at all; 64 covers them in one round (see fleet_scale_test.go).
	fleetFetchers = 64
	// fleetSettle bounds how long the load of the fleet waits for the members
	// that have not told their usage yet: it is not a figure before they do.
	fleetSettle = 5 * time.Second

	// releasesURL lists the releases of the tap, newest first. Binaries are
	// released there, among those of other tools.
	releasesURL = "https://api.github.com/repos/Fraser-Isbester/homebrew-tap/releases?per_page=30"
	// releaseTagPrefix marks the releases that are of this tool.
	releaseTagPrefix  = "bosun-"
	cacheSize         = 10
	cacheExpiry       = 1 * time.Hour
	bosunLatestRevKey = "bosunRev"
)

// ClusterInfoListener registers a listener for model changes.
type ClusterInfoListener interface {
	// ClusterInfoChanged notifies the cluster meta was changed.
	ClusterInfoChanged(prev, curr *ClusterMeta)

	// ClusterInfoUpdated notifies the cluster meta was updated.
	ClusterInfoUpdated(*ClusterMeta)
}

// ClusterMeta represents cluster meta data.
type ClusterMeta struct {
	Context, Cluster      string
	User                  string
	BosunVer, BosunLatest string
	K8sVer                string
	Cpu, Mem, Ephemeral   int
	// MetricsAvailable reports whether CPU and memory figures came from a
	// successful read, distinguishing 0% utilization from unavailable metrics.
	MetricsAvailable bool
	// Metrics tells which source the usage comes from. Its zero value is the
	// default source, which has nothing to tell.
	Metrics MetricsInfo
	// Fleet describes the fleet in fleet mode. It is nil with a single cluster.
	Fleet *FleetMeta
	// GPU tells what the GPUs of the cluster add up to. It is nil if it has
	// none, or in fleet mode, where the fleet tells.
	GPU *GPUMeta
	// State is the state of the connection of the cluster. With a fleet it is
	// what the members tell, in Fleet.
	State fleet.Health
	// Nodes tells the nodes of the cluster, or of the fleet in fleet mode.
	Nodes NodeMeta
	// Inbound is the rate of changes coming in from the cluster, or from the
	// fleet in fleet mode.
	Inbound InboundMeta
}

// GPUMeta tells what the GPUs of a cluster, or of the clusters of a fleet, add
// up to.
type GPUMeta struct {
	// Alloc is the number of GPUs the pods ask for, Total the number the nodes
	// can allocate.
	Alloc, Total int
	// Util is the mean utilization of the devices it is known of, in percent.
	// It is only worth telling if UtilKnown.
	Util      int
	UtilKnown bool
	// Idle is the number of allocated GPUs that do nothing. It is only worth
	// telling if IdleKnown.
	Idle      int
	IdleKnown bool
	// Reporting is the number of clusters that told what their GPUs are.
	Reporting int
	// Late is how many of them did not answer the last time they were asked.
	Late int
}

// newGPUMeta returns what a sum of GPUs tells, nil if there are none.
func newGPUMeta(s *gpu.Summary, reporting int) *GPUMeta {
	if s == nil || s.Total <= 0 {
		return nil
	}
	m := GPUMeta{Alloc: s.Alloc, Total: s.Total, Idle: s.Idle, IdleKnown: s.IdleKnown, Reporting: reporting}
	if u, ok := s.AvgUtil(); ok {
		m.Util, m.UtilKnown = int(math.Round(u)), true
	}

	return &m
}

func gpuDiffers(a, b *GPUMeta) bool {
	if a == nil || b == nil {
		return a != b
	}

	return *a != *b
}

// FleetMember describes a cluster of the fleet.
type FleetMember struct {
	// Name is the cluster (context) name.
	Name string
	// Alias is the short display name, blank if none.
	Alias string
	// Color is the configured display color, blank if none.
	Color string
	// Version is the server version, blank if unknown.
	Version string
	Health  fleet.Health
	// Metrics tells how the member's usage is served. It is the zero value
	// when the member is not measured.
	Metrics MetricsInfo
}

// Label is the name a member goes by.
func (m *FleetMember) Label() string {
	if m.Alias != "" {
		return m.Alias
	}

	return m.Name
}

// FleetMeta describes the fleet's members and aggregate resource usage.
type FleetMeta struct {
	// Name is the fleet name, blank for an ad-hoc fleet.
	Name    string
	Members []FleetMember
	// Cpu and Mem are the usage of the measured members over their capacity.
	Cpu, Mem int
	// Measured counts the members that reported their usage.
	Measured int
	// Late counts those of them that did not answer the last time they were
	// asked: their figures are from before.
	Late int
	// GPU tells what the GPUs of the members add up to. It is nil if they have
	// none.
	GPU *GPUMeta
	// Nodes tells what the nodes of the members that can be reached add up to.
	Nodes NodeMeta
	// Inbound is the rate of changes coming in from the members.
	Inbound InboundMeta
}

// Ready returns the number of members that are ready.
func (f *FleetMeta) Ready() int {
	var n int
	for i := range f.Members {
		if f.Members[i].Health == fleet.Ready {
			n++
		}
	}

	return n
}

// Status returns a concise human-readable fleet status string that degrades
// gracefully to "syncing 0/N…" or "offline" when 0 clusters are live.
func (f *FleetMeta) Status() string {
	total := len(f.Members)
	if total == 0 {
		return offlineWord
	}
	ready := f.Ready()
	if ready > 0 {
		return fmt.Sprintf("%d/%d live", ready, total)
	}
	for i := range f.Members {
		if f.Members[i].Health == fleet.Connecting || f.Members[i].Health == fleet.Syncing {
			return fmt.Sprintf("syncing 0/%d…", total)
		}
	}

	return offlineWord
}

// Label is the name of the fleet.
func (f *FleetMeta) Label() string {
	if f.Name == "" {
		return "ad-hoc"
	}

	return f.Name
}

func fleetDiffers(a, b *FleetMeta) bool {
	if a == nil || b == nil {
		return a != b
	}

	return a.Name != b.Name || a.Late != b.Late || a.Measured != b.Measured || !slices.Equal(a.Members, b.Members) || gpuDiffers(a.GPU, b.GPU) ||
		a.Nodes != b.Nodes || a.Inbound != b.Inbound
}

// FleetRef is a cluster of the fleet, as the header fetches its details.
type FleetRef struct {
	Name, Alias, Color string
	Health             fleet.Health
	// Version fetches the server version. It is nil if the cluster has no
	// connection.
	Version func(context.Context) (string, error)
	// Load fetches the cluster's usage. It is nil if the cluster has no
	// connection.
	Load func(context.Context) (client.ClusterMetrics, error)
	// Metrics tells how the cluster's metrics source fares. It is nil if the
	// cluster has no connection.
	Metrics func() client.MetricsStatus
	// GPU fetches what the cluster's GPUs add up to. It is nil if the cluster
	// has no connection.
	GPU func(context.Context) (gpu.Summary, error)
	// Nodes counts the nodes of the cluster, whether or not it has a source of
	// usage. It is nil if the cluster has no connection.
	Nodes func(context.Context) (NodeCount, error)
	// Changes tells how many changes its informers saw in a window. It is nil
	// if the cluster has no connection.
	Changes func(window time.Duration) uint64
}

// FleetView lists the clusters of the fleet.
type FleetView struct {
	Name    string
	Members []FleetRef
}

// FleetSource returns the fleet, or nil with a single cluster.
type FleetSource func() *FleetView

// NewClusterMeta returns a new instance.
func NewClusterMeta() *ClusterMeta {
	return &ClusterMeta{
		Context:   client.NA,
		Cluster:   client.NA,
		User:      client.NA,
		BosunVer:  client.NA,
		K8sVer:    client.NA,
		Cpu:       0,
		Mem:       0,
		Ephemeral: 0,
	}
}

// Deltas diffs cluster meta return true if different, false otherwise.
func (c *ClusterMeta) Deltas(n *ClusterMeta) bool {
	if c.Cpu != n.Cpu || c.Mem != n.Mem || c.Ephemeral != n.Ephemeral || c.MetricsAvailable != n.MetricsAvailable || c.Metrics != n.Metrics || gpuDiffers(c.GPU, n.GPU) {
		return true
	}
	if c.State != n.State || c.Nodes != n.Nodes || c.Inbound != n.Inbound {
		return true
	}

	if fleetDiffers(c.Fleet, n.Fleet) {
		return true
	}

	return c.Context != n.Context ||
		c.Cluster != n.Cluster ||
		c.User != n.User ||
		c.K8sVer != n.K8sVer ||
		c.BosunVer != n.BosunVer ||
		c.BosunLatest != n.BosunLatest
}

// ClusterInfo models cluster metadata.
type ClusterInfo struct {
	cluster   *Cluster
	factory   dao.Factory
	data      *ClusterMeta
	version   string
	cfg       *config.Bosun
	listeners []ClusterInfoListener
	cache     *cache.LRUExpireCache
	mx        sync.RWMutex

	fleetFn  FleetSource
	versions map[string]string
	loads    map[string]client.ClusterMetrics
	gpus     map[string]gpu.Summary
	nodes    map[string]NodeCount
	// asked holds, per member, the order in which it was last asked, which
	// tells whom to ask first: askSeq counts the members asked.
	asked  map[string]uint64
	askSeq uint64
	// cutOff holds the members the deadline cut off when last asked.
	cutOff map[string]bool
	// answered holds the members that told their usage, or why not, since they
	// are ready. settleFrom is when the load of the fleet started to wait on
	// the others.
	answered   map[string]struct{}
	settleFrom time.Time
	// filling holds the clusters whose nodes were still being listed when they
	// were last asked, a single one under its blank name.
	filling map[string]struct{}
	// fetchTimeout bounds the wait for the members of a fleet.
	fetchTimeout time.Duration
	// fetchers is how many members are asked at once, fleetFetchers if zero.
	fetchers int
	// refreshFn replaces the refresh in tests.
	refreshFn func()
	// stragglers counts the fetches in flight; tests join them.
	stragglers sync.WaitGroup
	// round numbers the fetches of the members. A fetch outlives its round when
	// a member is slow: the round each figure was last stored in keeps such a
	// straggler from overwriting what a later round told of the same member.
	round                         uint64
	loadRound, gpuRound, verRound rounds
	nodeRound                     rounds
	refreshing                    bool
	nextRefresh                   *refreshWait
}

// rounds tells, per member, the newest round that stored or cleared a figure.
type rounds map[string]uint64

// take tells if round may write for name: only a round that is not older than
// the last to write does. It becomes the latest if final, which a failure to
// answer in time is not: a slower answer of an earlier round is still the best
// there is.
func (r rounds) take(name string, round uint64, final bool) bool {
	if round < r[name] {
		return false
	}
	if final {
		r[name] = round
	}

	return true
}

// late counts the figures that the current round did not tell: they are what
// an earlier one did, kept for want of an answer.
func late[V any](r rounds, held map[string]V, round uint64) int {
	n := 0
	for name := range held {
		if r[name] < round {
			n++
		}
	}

	return n
}

// refreshWait is a refresh that callers queued behind a running one wait for.
type refreshWait struct {
	done    chan struct{}
	callers int
}

// NewClusterInfo returns a new instance.
func NewClusterInfo(f dao.Factory, v string, cfg *config.Bosun) *ClusterInfo {
	c := ClusterInfo{
		factory: f,
		cluster: NewCluster(f),
		data:    NewClusterMeta(),
		version: v,
		cfg:     cfg,
		cache:   cache.NewLRUExpireCache(cacheSize),
	}

	return &c
}

func (c *ClusterInfo) fetchBosunLatestRev() string {
	rev, ok := c.cache.Get(bosunLatestRevKey)
	if ok {
		return rev.(string)
	}

	latestRev, err := fetchLatestRev()
	if err != nil {
		slog.Warn("bosun latest rev fetch failed", slogs.Error, err)
	} else {
		c.cache.Add(bosunLatestRevKey, latestRev, cacheExpiry)
	}

	return latestRev
}

// Reset resets context and reload.
func (c *ClusterInfo) Reset(f dao.Factory) {
	if f == nil {
		return
	}
	c.Rebind(f)
	c.Refresh()
}

// SetFleetSource has the model describe the fleet in fleet mode.
func (c *ClusterInfo) SetFleetSource(fn FleetSource) {
	c.mx.Lock()
	defer c.mx.Unlock()

	c.fleetFn = fn
}

// SetFleetFetchTimeout bounds how long a refresh waits on the members of a
// fleet. Zero restores the default.
func (c *ClusterInfo) SetFleetFetchTimeout(d time.Duration) {
	c.mx.Lock()
	defer c.mx.Unlock()

	c.fetchTimeout = d
}

// fleetMeta describes the fleet. Versions are fetched concurrently, a few at
// a time, and waited for at most fetchTimeout: a slow member keeps the version
// last seen, and its answer is kept for the next refresh.
func (c *ClusterInfo) fleetMeta(v *FleetView) *FleetMeta {
	c.mx.Lock()
	if c.versions == nil {
		c.versions = make(map[string]string)
	}
	if c.loads == nil {
		c.loads = make(map[string]client.ClusterMetrics)
	}
	if c.gpus == nil {
		c.gpus = make(map[string]gpu.Summary)
	}
	if c.nodes == nil {
		c.nodes = make(map[string]NodeCount)
	}
	if c.answered == nil {
		c.answered = make(map[string]struct{})
	}
	if c.loadRound == nil {
		c.loadRound, c.gpuRound, c.verRound, c.nodeRound = make(rounds), make(rounds), make(rounds), make(rounds)
	}
	c.round++
	round := c.round
	c.forgetLeft(v, round)
	for _, m := range v.Members {
		// Every member asked has rounds to close when it leaves, even one
		// that never answered.
		for _, r := range []rounds{c.loadRound, c.gpuRound, c.verRound, c.nodeRound} {
			r[m.Name] += 0
		}
		if m.Nodes == nil || m.Health != fleet.Live {
			// A cluster that can't be reached, or whose cache is frozen, is left out, and what it told
			// before is not kept as current.
			c.nodeRound.take(m.Name, round, true)
			delete(c.nodes, m.Name)
		}
		if m.Load == nil || m.Health != fleet.Ready {
			// What can't be measured now doesn't count in the fleet's load.
			c.loadRound.take(m.Name, round, true)
			delete(c.loads, m.Name)
			delete(c.answered, m.Name)
		}
		if m.GPU == nil || m.Health != fleet.Ready {
			c.gpuRound.take(m.Name, round, true)
			delete(c.gpus, m.Name)
		}
	}
	timeout := cmp.Or(c.fetchTimeout, fleetFetchTimeout)
	c.mx.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c.askMembers(ctx, v, round)

	c.mx.Lock()
	defer c.mx.Unlock()
	// A fetch from before a cluster left may have stored its figures meanwhile.
	c.forgetLeft(v, round)
	meta := &FleetMeta{Name: v.Name, Members: make([]FleetMember, 0, len(v.Members))}
	for _, m := range v.Members {
		meta.Members = append(meta.Members, FleetMember{
			Name:    m.Name,
			Alias:   m.Alias,
			Color:   m.Color,
			Version: c.versions[m.Name],
			Health:  m.Health,
			Metrics: c.memberMetrics(&m),
		})
	}

	c.setLoad(v, meta, round)
	c.setNodes(v, meta, round)
	meta.Inbound = fleetInbound(v)

	sum := c.gpuTotal()
	meta.GPU = newGPUMeta(&sum, len(c.gpus))
	if meta.GPU != nil {
		meta.GPU.Late = late(c.gpuRound, c.gpus, round)
	}

	return meta
}

// askMembers asks the members that can be reached, at most fleetFetchers at a
// time, until all are asked or ctx is over. A fleet too big for one round is
// covered by the next ones: the members are asked in turn, those that were
// asked longest ago first, and so a few that hang cost a place once a turn, not
// in every round, and none is left behind for good.
func (c *ClusterInfo) askMembers(ctx context.Context, v *FleetView, round uint64) {
	var todo []*FleetRef
	for i := range v.Members {
		m := &v.Members[i]
		if (m.Version == nil && m.Nodes == nil) || (m.Health != fleet.Ready && m.Health != fleet.Degraded) {
			continue
		}
		todo = append(todo, m)
	}
	if len(todo) == 0 {
		return
	}
	c.mx.Lock()
	if c.asked == nil {
		c.asked = make(map[string]uint64)
	}
	last := maps.Clone(c.asked)
	c.mx.Unlock()
	slices.SortStableFunc(todo, func(a, b *FleetRef) int { return cmp.Compare(last[a.Name], last[b.Name]) })

	queue := make(chan *FleetRef, len(todo))
	for _, m := range todo {
		queue <- m
	}
	close(queue)

	workers := min(cmp.Or(c.fetchers, fleetFetchers), len(todo))
	done := make(chan struct{}, workers)
	for range workers {
		c.stragglers.Add(1)
		go func() {
			defer c.stragglers.Done()
			defer func() { done <- struct{}{} }()
			for m := range queue {
				if ctx.Err() != nil {
					return
				}
				c.mx.Lock()
				c.askSeq++
				prev := c.asked[m.Name]
				c.asked[m.Name] = c.askSeq
				c.mx.Unlock()
				c.fetchMember(ctx, m, round)
				c.settleAsked(ctx, m.Name, prev)
			}
		}()
	}
wait:
	for range workers {
		select {
		case <-done:
		case <-ctx.Done():
			break wait
		}
	}
}

// settleAsked says what asking a member came to. One that the deadline cut off
// is asked first the next time, once: it may only have been unlucky in its
// place. One that is cut off again keeps the place it was asked in, at the back.
func (c *ClusterInfo) settleAsked(ctx context.Context, name string, prev uint64) {
	c.mx.Lock()
	defer c.mx.Unlock()
	if c.cutOff == nil {
		c.cutOff = make(map[string]bool)
	}
	switch {
	case ctx.Err() == nil:
		delete(c.cutOff, name)
	case !c.cutOff[name]:
		c.cutOff[name] = true
		c.asked[name] = prev
	}
}

// setNodes adds up the nodes of the members that told. The lock is held.
func (c *ClusterInfo) setNodes(v *FleetView, meta *FleetMeta, round uint64) {
	n := NodeMeta{Reporting: len(c.nodes), Clusters: len(v.Members), Late: late(c.nodeRound, c.nodes, round)}
	for _, k := range c.nodes {
		n.Ready, n.Total = n.Ready+k.Ready, n.Total+k.Total
	}
	meta.Nodes = n
}

// fleetInbound sums the changes the informers of the members saw. Silence is
// quiet only if every member can be reached.
func fleetInbound(v *FleetView) InboundMeta {
	var n uint64
	reachable := len(v.Members) > 0
	for i := range v.Members {
		m := &v.Members[i]
		if m.Health != fleet.Live {
			reachable = false
		}
		if m.Changes != nil && (m.Health == fleet.Live || m.Health == fleet.Stale) {
			n += m.Changes(inboundWindow)
		}
	}

	return newInbound(n, reachable)
}

// forgetLeft drops what was told of the clusters that are not members of v, or
// of every cluster if v is nil: a cluster that left does not count in the
// fleet, and one that comes back starts afresh. Their rounds are not dropped
// but closed at round, which is newer than any fetch still out for them: an
// answer from before a cluster left is not taken once it is back. The lock is
// held.
func (c *ClusterInfo) forgetLeft(v *FleetView, round uint64) {
	in := make(map[string]struct{})
	if v != nil {
		for _, m := range v.Members {
			in[m.Name] = struct{}{}
		}
	}
	for _, r := range []rounds{c.loadRound, c.gpuRound, c.verRound, c.nodeRound} {
		for name := range r {
			if _, ok := in[name]; !ok {
				r[name] = round
			}
		}
	}
	forgetOthers(c.loads, in)
	forgetOthers(c.gpus, in)
	forgetOthers(c.nodes, in)
	forgetOthers(c.filling, in)
	forgetOthers(c.asked, in)
	forgetOthers(c.cutOff, in)
	forgetOthers(c.versions, in)
	forgetOthers(c.answered, in)
}

// forgetOthers deletes the entries of held whose name is not in keep.
func forgetOthers[V any](held map[string]V, keep map[string]struct{}) {
	for name := range held {
		if _, ok := keep[name]; !ok {
			delete(held, name)
		}
	}
}

// setLoad tells the load of the fleet in its meta. The lock is held.
func (c *ClusterInfo) setLoad(v *FleetView, meta *FleetMeta, round uint64) {
	// The load of a fleet is its total usage over its total capacity, not the
	// mean of its clusters' percentages: big clusters weigh more.
	var mx client.ClusterMetrics
	for _, l := range c.loads {
		mx.Add(&l)
	}
	meta.Measured, meta.Late = len(c.loads), late(c.loadRound, c.loads, round)
	meta.Cpu, meta.Mem = client.ToPercentage(mx.UsedCPU, mx.AllocCPU), client.ToPercentage(mx.UsedMEM, mx.AllocMEM)
	if c.settling(v) {
		// A figure over the members that answered first is not the fleet's.
		meta.Measured, meta.Late, meta.Cpu, meta.Mem = 0, 0, 0, 0
		if p := c.prevFleet(); p != nil {
			meta.Measured, meta.Late, meta.Cpu, meta.Mem = p.Measured, p.Late, p.Cpu, p.Mem
		}
	}
}

// prevFleet returns what the last refresh told of the fleet, nil if nothing.
// The lock is held.
func (c *ClusterInfo) prevFleet() *FleetMeta {
	if c.data == nil {
		return nil
	}

	return c.data.Fleet
}

// settling tells if a member that is ready and has a usage to tell has not
// told it yet, or one is still connecting and may have one, for no longer than
// fleetSettle. The lock is held.
func (c *ClusterInfo) settling(v *FleetView) bool {
	for _, m := range v.Members {
		_, answered := c.answered[m.Name]
		switch {
		case m.Health == fleet.Connecting:
		case m.Load == nil || m.Health != fleet.Ready || answered:
			continue
		}
		if c.settleFrom.IsZero() {
			c.settleFrom = time.Now()
		}

		return time.Since(c.settleFrom) < fleetSettle
	}
	c.settleFrom = time.Time{}

	return false
}

// fetchMember asks a member for its load, GPUs and version, and keeps what it
// answers unless a later round has told better.
func (c *ClusterInfo) fetchMember(ctx context.Context, m *FleetRef, round uint64) {
	// Nodes first: they are counted whatever the usage says, and whether or not
	// there is a source of it.
	c.fetchNodes(ctx, m, round)
	if m.Version == nil {
		return
	}
	if m.Load != nil && m.Health == fleet.Ready {
		mx, err := m.Load(ctx)
		// Judged once: the deadline may pass between two looks at it.
		told := err == nil || ctx.Err() == nil
		c.mx.Lock()
		// An answer that comes after a later round has told better is dropped;
		// one that comes late and finds nothing newer stands.
		if c.loadRound.take(m.Name, round, told) {
			if told {
				// Not having answered in time is not an answer; a usage that
				// came late is.
				c.answered[m.Name] = struct{}{}
			}
			switch {
			case err == nil:
				c.loads[m.Name] = mx
			case told:
				// The member says it has no usage to tell.
				delete(c.loads, m.Name)
			default:
				// It did not answer in time, which tells nothing: the figure
				// of an earlier round stays, and is shown as late.
			}
		}
		c.mx.Unlock()
	}
	c.fetchGPU(ctx, m, round)
	ver, err := m.Version(ctx)
	if err != nil || ver == "" {
		return
	}
	c.mx.Lock()
	if c.verRound.take(m.Name, round, true) {
		c.versions[m.Name] = ver
	}
	c.mx.Unlock()
}

// setFilling notes whether the nodes of a cluster are still being listed, as
// the error of asking for them tells. The lock is held.
func (c *ClusterInfo) setFilling(name string, err error) {
	if !errors.Is(err, ErrNodesPending) {
		delete(c.filling, name)
		return
	}
	if c.filling == nil {
		c.filling = make(map[string]struct{})
	}
	c.filling[name] = struct{}{}
}

// NodesFilling tells if a cluster was still listing its nodes at the last
// refresh: the count will be better in a moment.
func (c *ClusterInfo) NodesFilling() bool {
	c.mx.Lock()
	defer c.mx.Unlock()

	return len(c.filling) > 0
}

// fetchNodes keeps the node count of a member, or forgets it if it can't be
// told, a cache that is still filling among the reasons: that is no count of
// zero. A round older than the one that last stored it is dropped.
func (c *ClusterInfo) fetchNodes(ctx context.Context, m *FleetRef, round uint64) {
	if m.Nodes == nil || m.Health != fleet.Live {
		return
	}
	n, err := m.Nodes(ctx)
	told := err == nil || ctx.Err() == nil
	c.mx.Lock()
	defer c.mx.Unlock()
	if !c.nodeRound.take(m.Name, round, told) {
		return
	}
	c.setFilling(m.Name, err)
	switch {
	case err == nil:
		c.nodes[m.Name] = n
	case told:
		delete(c.nodes, m.Name)
	default:
		// Not answering in time tells nothing: the earlier count stays, late.
	}
}

// fetchGPU keeps what the GPUs of a member add up to, or forgets it if they
// can't be told. A round older than the one that last stored them is dropped.
func (c *ClusterInfo) fetchGPU(ctx context.Context, m *FleetRef, round uint64) {
	if m.GPU == nil || m.Health != fleet.Ready {
		return
	}
	sum, err := m.GPU(ctx)
	told := err == nil || ctx.Err() == nil
	c.mx.Lock()
	defer c.mx.Unlock()
	if !c.gpuRound.take(m.Name, round, told) {
		return
	}
	switch {
	case err == nil:
		c.gpus[m.Name] = sum
	case told:
		delete(c.gpus, m.Name)
	default:
		// Not answering in time tells nothing: what an earlier round told
		// stays, and is shown as late.
	}
}

// gpuTotal adds up the GPUs of the members. The lock is held.
func (c *ClusterInfo) gpuTotal() gpu.Summary {
	var sum gpu.Summary
	for _, g := range c.gpus {
		sum.Alloc, sum.Total = sum.Alloc+g.Alloc, sum.Total+g.Total
		sum.Measured, sum.UtilSum = sum.Measured+g.Measured, sum.UtilSum+g.UtilSum
		sum.Idle, sum.IdleKnown = sum.Idle+g.Idle, sum.IdleKnown || g.IdleKnown
	}

	return sum
}

// clusterGPU tells what the GPUs of the cluster add up to, nil if it has none
// or they can't be told.
func clusterGPU(fn func(context.Context) (gpu.Summary, error), f dao.Factory) *GPUMeta {
	timeout := fleetFetchTimeout
	if f != nil && f.Client() != nil && f.Client().Config() != nil {
		timeout = f.Client().Config().CallTimeout()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	sum, err := fn(ctx)
	if err != nil {
		return nil
	}

	return newGPUMeta(&sum, 1)
}

// Rebind points the model to a new factory without refreshing.
// Use it when the connection backing the factory changed.
func (c *ClusterInfo) Rebind(f dao.Factory) {
	if f == nil {
		return
	}

	c.mx.Lock()
	defer c.mx.Unlock()
	c.factory, c.cluster, c.data = f, NewCluster(f), NewClusterMeta()
}

// Refresh fetches the latest cluster meta. Callers that come while one is
// running share the next, which starts once it is over: one refresh at a time,
// and whoever asks gets one that began after the call.
func (c *ClusterInfo) Refresh() {
	c.mx.Lock()
	if c.refreshing {
		if c.nextRefresh == nil {
			c.nextRefresh = &refreshWait{done: make(chan struct{})}
		}
		w := c.nextRefresh
		w.callers++
		c.mx.Unlock()
		<-w.done

		return
	}
	c.refreshing = true
	c.mx.Unlock()

	c.runRefresh()
	for {
		c.mx.Lock()
		w := c.nextRefresh
		c.nextRefresh = nil
		if w == nil {
			c.refreshing = false
			c.mx.Unlock()

			return
		}
		c.mx.Unlock()
		c.runRefresh()
		close(w.done)
	}
}

func (c *ClusterInfo) runRefresh() {
	if c.refreshFn != nil {
		c.refreshFn()
		return
	}
	c.refresh()
}

// stateWithNodes is the state of a cluster that answers, given the error of
// counting its nodes. A cache still filling means all that is known is that
// the server answers, which is not live.
func stateWithNodes(err error) fleet.Health {
	if errors.Is(err, ErrNodesPending) {
		return fleet.Syncing
	}

	return fleet.Live
}

// singleNodes counts the nodes of the one cluster, which are read whole or not
// at all, and never as zero, and tells the state that makes of it.
func (c *ClusterInfo) singleNodes(ctx context.Context, cluster *Cluster) (NodeMeta, fleet.Health) {
	n, err := cluster.Nodes(ctx)
	c.mx.Lock()
	c.setFilling("", err)
	c.mx.Unlock()
	if err != nil {
		return NodeMeta{Clusters: 1}, stateWithNodes(err)
	}

	return NodeMeta{Ready: n.Ready, Total: n.Total, Reporting: 1, Clusters: 1}, fleet.Live
}

// settleSingle has the state of the one cluster and its rate of changes agree:
// one that was not connected to is offline, and its silence is not calm, nor
// is that of a cache still filling.
func settleSingle(data *ClusterMeta) {
	switch data.State {
	case fleet.Live:
	case fleet.Syncing:
		data.Inbound = newInbound(data.Inbound.Changes, false)
	default:
		data.State = fleet.Offline
		data.Inbound = newInbound(0, false)
	}
}

func (c *ClusterInfo) refresh() {
	c.mx.RLock()
	factory, cluster := c.factory, c.cluster
	c.mx.RUnlock()

	data := NewClusterMeta()
	if factory != nil && factory.Client() != nil && cluster != nil && factory.Client().ConnectionOK() {
		data.Context = cluster.ContextName()
		data.Cluster = cluster.ClusterName()
		data.User = cluster.UserName()
		data.K8sVer = cluster.Version()
		ctx, cancel := context.WithTimeout(context.Background(), factory.Client().Config().CallTimeout())
		defer cancel()
		// Counted before the usage, which may fail or not exist.
		data.Nodes, data.State = c.singleNodes(ctx, cluster)
		data.Inbound = clusterInbound(factory)
		var mx client.ClusterMetrics
		err := cluster.Metrics(ctx, &mx)
		if err == nil {
			data.Cpu, data.Mem, data.Ephemeral = mx.PercCPU, mx.PercMEM, mx.PercEphemeral
			data.MetricsAvailable = true
		}
		data.Metrics = newMetricsInfo(client.DialMetrics(factory.Client()).Status(), err != nil)
	}
	c.mx.RLock()
	fleetFn := c.fleetFn
	c.mx.RUnlock()
	if fleetFn != nil {
		v := fleetFn()
		if v != nil && len(v.Members) == 1 && v.Members[0].GPU != nil {
			data.GPU = clusterGPU(v.Members[0].GPU, factory)
		}
		if v != nil && len(v.Members) > 1 {
			data.Fleet = c.fleetMeta(v)
			if data.Fleet.Measured > 0 {
				data.Cpu, data.Mem = data.Fleet.Cpu, data.Fleet.Mem
				data.MetricsAvailable = true
			} else {
				data.Cpu, data.Mem = 0, 0
				data.MetricsAvailable = false
			}
		} else {
			// Out of fleet mode nothing of the members is shown or kept.
			c.mx.Lock()
			c.round++
			c.forgetLeft(nil, c.round)
			c.mx.Unlock()
		}
	}
	if data.Fleet == nil {
		settleSingle(data)
	}
	if data.Fleet != nil {
		data.Nodes, data.Inbound = data.Fleet.Nodes, data.Fleet.Inbound
		data.State = fleetState(data.Fleet)
	}
	data.BosunVer = c.version
	v1 := NewSemVer(data.BosunVer)

	var latestRev string
	if c.cfg != nil && !c.cfg.SkipLatestRevCheck {
		latestRev = c.fetchBosunLatestRev()
	}
	v2 := NewSemVer(latestRev)

	data.BosunVer, data.BosunLatest = v1.String(), v2.String()
	if v1.IsCurrent(v2) {
		data.BosunLatest = ""
	}

	c.mx.RLock()
	prev := c.data
	c.mx.RUnlock()
	if prev.Deltas(data) {
		c.fireMetaChanged(prev, data)
	} else {
		c.fireNoMetaChanged(data)
	}
	c.mx.Lock()
	c.data = data
	c.mx.Unlock()
}

// fleetState is the state of the fleet as one connection: live if every member
// is, else the worst of them.
func fleetState(f *FleetMeta) fleet.Health {
	s := f.Counts()
	switch {
	case s.Live == s.Total && s.Total > 0:
		return fleet.Live
	case s.Live == 0 && s.Stale == 0 && s.Offline == s.Total:
		return fleet.Offline
	case s.Stale > 0 || s.Offline > 0:
		return fleet.Stale
	case s.Syncing > 0:
		return fleet.Syncing
	default:
		return fleet.Connecting
	}
}

// clusterInbound is the rate of changes of the one cluster, from the cache it
// reads.
func clusterInbound(f dao.Factory) InboundMeta {
	w, ok := f.(interface {
		Changes(window time.Duration) uint64
	})
	if !ok {
		return newInbound(0, true)
	}

	return newInbound(w.Changes(inboundWindow), true)
}

// AddListener adds a new model listener.
func (c *ClusterInfo) AddListener(l ClusterInfoListener) {
	c.listeners = append(c.listeners, l)
}

// RemoveListener delete a listener from the list.
func (c *ClusterInfo) RemoveListener(l ClusterInfoListener) {
	victim := -1
	for i, lis := range c.listeners {
		if lis == l {
			victim = i
			break
		}
	}

	if victim >= 0 {
		c.listeners = append(c.listeners[:victim], c.listeners[victim+1:]...)
	}
}

func (c *ClusterInfo) fireMetaChanged(prev, cur *ClusterMeta) {
	for _, l := range c.listeners {
		l.ClusterInfoChanged(prev, cur)
	}
}

func (c *ClusterInfo) fireNoMetaChanged(data *ClusterMeta) {
	for _, l := range c.listeners {
		l.ClusterInfoUpdated(data)
	}
}

// Helpers...

func fetchLatestRev() (string, error) {
	slog.Debug("Fetching latest bosun rev...")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, http.NoBody)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("listing releases: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	v, err := latestRev(b)
	if err != nil {
		return "", err
	}
	slog.Debug("Bosun latest rev", slogs.Revision, v)

	return v, nil
}

// latestRev picks the newest release of this tool out of a listing of the
// tap's releases, which comes newest first. Drafts and pre-releases are not
// versions to tell anyone to move to.
func latestRev(listing []byte) (string, error) {
	var rels []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.Unmarshal(listing, &rels); err != nil {
		return "", err
	}
	for _, r := range rels {
		if v, ok := strings.CutPrefix(r.Tag, releaseTagPrefix); ok && !r.Draft && !r.Prerelease {
			return v, nil
		}
	}

	return "", errors.New("no version found")
}
