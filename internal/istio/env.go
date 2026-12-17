// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package istio

import (
	"context"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/fleet"
)

const (
	// KeyEnv is the context key of the Env the Istio models read.
	KeyEnv internal.ContextKey = "istioEnv"
	// KeyDrift is the context key of the DriftOpts of the drift model.
	KeyDrift internal.ContextKey = "istioDrift"

	// DefaultTimeout bounds what is asked of one cluster by default.
	DefaultTimeout = 4 * time.Second
)

// Member is a cluster of the fleet, as the Istio models see it.
type Member struct {
	// Name identifies the cluster: it is the name of its session.
	Name string
	// Context is the kube context of the cluster.
	Context string
	// Display is what to call the cluster: its alias, else its context.
	Display string
	// Health tells how the connection to the cluster is doing.
	Health string
	// Why is what the last dial or check of the cluster failed with, blank if
	// it did not fail. It is for people to read.
	Why string
	// Ready is true if the cluster can be asked for data.
	Ready bool
	// Current is true for the cluster of the app's current context.
	Current bool
	// Factory reads the cluster. It is nil if the cluster is not connected.
	Factory dao.Factory
}

// Env is what the Istio models need of the app.
type Env struct {
	// Members lists the clusters, the current context first.
	Members func() []Member
	// RootNS is the Istio root namespace.
	RootNS string
	// Timeout bounds what is asked of each cluster. DefaultTimeout if zero.
	Timeout time.Duration
	// Cache keeps mesh identities across refreshes. Nothing is kept if nil.
	Cache *Cache
}

func (e *Env) timeout() time.Duration {
	if e.Timeout > 0 {
		return e.Timeout
	}

	return DefaultTimeout
}

func (e *Env) rootNS() string {
	return rootOr(e.RootNS)
}

// collectMembers fans out fn across members using fleet.Each with bounded
// concurrency and per-cluster timeouts, preserving member order.
func collectMembers[T any](
	ctx context.Context,
	timeout time.Duration,
	members []Member,
	fn func(context.Context, *Member) (T, error),
) fleet.CollectSummary[T] {
	raw := fleet.Each(ctx, members, fleet.EachOptions{Timeout: timeout}, func(cctx context.Context, m Member) (T, error) {
		return fn(cctx, &m)
	})

	results := make([]fleet.CollectResult[T], len(raw))
	var failures []fleet.CollectResult[T]
	for i, r := range raw {
		cr := fleet.CollectResult[T]{
			Cluster:  fleet.ClusterName(r.Member.Name),
			Value:    r.Value,
			Err:      r.Err,
			TimedOut: r.TimedOut,
			Duration: r.Duration,
		}
		results[i] = cr
		if cr.Err != nil {
			failures = append(failures, cr)
		}
	}

	return fleet.CollectSummary[T]{
		Results:  results,
		Failures: failures,
	}
}

// WithEnv adds the env to a model context.
func WithEnv(ctx context.Context, e *Env) context.Context {
	return context.WithValue(ctx, KeyEnv, e)
}

// EnvFrom returns the env of a model context.
func EnvFrom(ctx context.Context) (*Env, bool) {
	e, ok := ctx.Value(KeyEnv).(*Env)

	return e, ok && e != nil && e.Members != nil
}

// DriftOpts tunes the drift model.
type DriftOpts struct {
	// Kinds restricts the workload kinds. All if empty.
	Kinds []string
	// OnlyDrifted hides the workloads that do not drift.
	OnlyDrifted bool
	// Stats, if set, is told what the last listing found.
	Stats *DriftStats
}

// WithDrift adds drift options to a model context.
func WithDrift(ctx context.Context, o *DriftOpts) context.Context {
	return context.WithValue(ctx, KeyDrift, o)
}

// DriftStats is what the last drift listing found, for the view's title.
type DriftStats struct {
	mx      sync.Mutex
	drifted int
	total   int
	failed  []string
}

// Set records a listing.
func (s *DriftStats) Set(drifted, total int, failed []string) {
	s.mx.Lock()
	defer s.mx.Unlock()

	s.drifted, s.total, s.failed = drifted, total, failed
}

// Snapshot returns the last listing: the workloads that drift, all the
// workloads, and the names of the clusters that could not be read.
func (s *DriftStats) Snapshot() (drifted, total int, failed []string) {
	s.mx.Lock()
	defer s.mx.Unlock()

	return s.drifted, s.total, append([]string(nil), s.failed...)
}
