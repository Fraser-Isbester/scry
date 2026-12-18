// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet

import (
	"context"
	"time"
)

const (
	defaultCollectorConcurrency = 16
	defaultCollectorTimeout     = 5 * time.Second
)

// CollectResult holds the outcome of a fan-out operation for one cluster.
type CollectResult[T any] struct {
	Cluster  ClusterName
	Session  *Session
	Value    T
	Err      error
	TimedOut bool
	Duration time.Duration
}

// CollectSummary aggregates the outcomes of a Collector run.
type CollectSummary[T any] struct {
	Results  []CollectResult[T]
	Failures []CollectResult[T]
}

// Collector runs a per-cluster function across a set of sessions with bounded
// concurrency, per-cluster timeouts, and partial-failure tracking.
type Collector[T any] struct {
	Concurrency int
	Timeout     time.Duration
}

// NewCollector returns a Collector with the given concurrency limit and
// per-cluster timeout. Zero/negative values fall back to defaults (16, 5s).
func NewCollector[T any](concurrency int, timeout time.Duration) *Collector[T] {
	if concurrency < 1 {
		concurrency = defaultCollectorConcurrency
	}
	if timeout <= 0 {
		timeout = defaultCollectorTimeout
	}

	return &Collector[T]{
		Concurrency: concurrency,
		Timeout:     timeout,
	}
}

// Collect runs fn across sessions using a bounded worker pool and per-cluster
// timeouts. Results preserve the order of sessions. A failure or timeout on one
// cluster never cancels or blocks other clusters.
func (c *Collector[T]) Collect(
	ctx context.Context,
	sessions []*Session,
	fn func(context.Context, *Session) (T, error),
) CollectSummary[T] {
	if len(sessions) == 0 {
		return CollectSummary[T]{}
	}

	raw := Each(ctx, sessions, EachOptions{
		Concurrency: c.Concurrency,
		Timeout:     c.Timeout,
	}, fn)

	results := make([]CollectResult[T], len(raw))
	var failures []CollectResult[T]
	for i, r := range raw {
		cr := CollectResult[T]{
			Cluster:  r.Member.Name(),
			Session:  r.Member,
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

	return CollectSummary[T]{
		Results:  results,
		Failures: failures,
	}
}
