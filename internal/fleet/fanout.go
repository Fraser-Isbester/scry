// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/dao"
)

const (
	// DefaultFanOutConcurrency is the default max concurrent per-cluster operations.
	DefaultFanOutConcurrency = defaultCollectorConcurrency
	// DefaultFanOutTimeout is the default per-cluster timeout when none is specified.
	DefaultFanOutTimeout = defaultCollectorTimeout
)

// Member is a point-in-time snapshot of a cluster session in a fleet.
type Member struct {
	Name    ClusterName
	Health  Health
	Ready   bool
	Err     error
	Session *Session
	Factory dao.Factory
}

// Snapshot returns a point-in-time slice of all fleet members in fleet order.
func (f *Fleet) Snapshot() []Member {
	if f == nil {
		return nil
	}
	sessions := f.Sessions()
	out := make([]Member, len(sessions))
	for i, s := range sessions {
		fac := s.Factory()
		var df dao.Factory
		if fac != nil {
			df = fac
		}
		out[i] = Member{
			Name:    s.Name(),
			Health:  s.Health(),
			Ready:   s.Usable(PurposeRead).State != UsableRefuse,
			Err:     s.Err(),
			Session: s,
			Factory: df,
		}
	}

	return out
}

// EachOptions configures a fleet.Each fan-out run.
type EachOptions struct {
	// Concurrency bounds how many members run in parallel.
	// Zero or negative falls back to DefaultFanOutConcurrency (16).
	Concurrency int
	// Timeout bounds each individual member call.
	// Zero or negative falls back to DefaultFanOutTimeout (5s).
	Timeout time.Duration
}

// Result holds the outcome of running a function for one member.
type Result[M, T any] struct {
	Member   M
	Value    T
	Err      error
	TimedOut bool
	Duration time.Duration
}

// Each runs fn across members with bounded concurrency and per-member timeouts,
// preserving the order of members. A failure or timeout on one member never
// cancels or blocks other members.
func Each[M, T any](
	ctx context.Context,
	members []M,
	opts EachOptions,
	fn func(context.Context, M) (T, error),
) []Result[M, T] {
	if len(members) == 0 {
		return nil
	}
	conc := opts.Concurrency
	if conc < 1 {
		conc = DefaultFanOutConcurrency
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultFanOutTimeout
	}

	results := make([]Result[M, T], len(members))
	workers := min(conc, len(members))

	type job struct {
		idx int
		m   M
	}
	jobs := make(chan job)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for j := range jobs {
				start := time.Now()
				res := Result[M, T]{Member: j.m}
				if err := ctx.Err(); err != nil {
					res.Err = err
					res.Duration = time.Since(start)
					results[j.idx] = res
					continue
				}
				cctx, cancel := context.WithTimeout(ctx, timeout)
				val, err := fn(cctx, j.m)
				cancel()
				res.Value = val
				res.Err = err
				res.TimedOut = errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil
				res.Duration = time.Since(start)
				results[j.idx] = res
			}
		}()
	}

	for i, m := range members {
		jobs <- job{idx: i, m: m}
	}
	close(jobs)
	wg.Wait()

	return results
}
