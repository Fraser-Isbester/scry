// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const simClusters = 120

// simLatency is the time a call to a cluster takes: most answer in the time of
// a round trip, a tenth are slow.
func simLatency(r *rand.Rand, base, spread, tail time.Duration) time.Duration {
	d := base + time.Duration(r.Int64N(int64(spread)))
	if r.IntN(10) == 0 {
		d += tail/2 + time.Duration(r.Int64N(int64(tail)))
	}

	return d
}

// simFleet makes n clusters that answer after a realistic delay, on a virtual
// clock. Version is the server version (one round trip), Load the usage (a call
// to the metrics API, slower). Counting nodes reads a local cache. hung of them
// do not answer until the deadline.
func simFleet(n, hung int, seed uint64) *FleetView {
	r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // a seeded simulation, not security
	v := &FleetView{Name: "sim"}
	for i := range n {
		verLat := simLatency(r, 50*time.Millisecond, 150*time.Millisecond, 600*time.Millisecond)
		loadLat := simLatency(r, 100*time.Millisecond, 200*time.Millisecond, 900*time.Millisecond)
		stuck := i < hung
		wait := func(ctx context.Context, d time.Duration) error {
			if stuck {
				<-ctx.Done()

				return ctx.Err()
			}
			select {
			case <-time.After(d):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		v.Members = append(v.Members, FleetRef{
			Name:   fmt.Sprintf("cluster-%03d", i),
			Health: fleet.Live,
			Version: func(ctx context.Context) (string, error) {
				return "v1.30.0", wait(ctx, verLat)
			},
			Load: func(ctx context.Context) (client.ClusterMetrics, error) {
				return client.ClusterMetrics{UsedCPU: 1, AllocCPU: 2, UsedMEM: 1, AllocMEM: 2}, wait(ctx, loadLat)
			},
			Nodes: nodes(9, 10),
		})
	}

	return v
}

// covered counts the members that answered in this round: their usage and
// version were told by it.
func covered(c *ClusterInfo, round uint64) int {
	c.mx.Lock()
	defer c.mx.Unlock()
	n := 0
	for name := range c.loadRound {
		if c.loadRound[name] == round && c.verRound[name] == round {
			n++
		}
	}

	return n
}

type scaleResult struct {
	firstRound   time.Duration
	covered      int
	roundsForAll int
	seen         int
}

// measure refreshes a simulated fleet with the given concurrency, on a virtual
// clock, and tells how long the first round took and how much of the fleet it
// covered, and how many rounds it took to cover the whole of it.
func measure(t *testing.T, fetchers, hung int) scaleResult {
	t.Helper()
	var res scaleResult
	synctest.Test(t, func(*testing.T) {
		c := &ClusterInfo{fetchers: fetchers}
		v := simFleet(simClusters, hung, 7)
		seen := map[string]bool{}
		for round := 1; round <= 40; round++ {
			start := time.Now()
			c.fleetMeta(v)
			took := time.Since(start)
			c.stragglers.Wait()
			if round == 1 {
				res.firstRound, res.covered = took, covered(c, 1)
			}
			c.mx.Lock()
			for name := range c.loadRound {
				if c.loadRound[name] == uint64(round) {
					seen[name] = true
				}
			}
			c.mx.Unlock()
			if len(seen) >= simClusters-hung && res.roundsForAll == 0 {
				res.roundsForAll = round
			}
		}
		res.seen = len(seen)
	})

	return res
}

// TestFleetScaleSweep measures how a refresh of 120 clusters with realistic
// latency fares at several concurrencies, with and without clusters that hang.
// It tells the figures, and holds the one chosen to them.
func TestFleetScaleSweep(t *testing.T) {
	for _, hung := range []int{0, 8} {
		for _, n := range []int{4, 8, 16, 24, 32, 48, 64, 96, 128} {
			r := measure(t, n, hung)
			t.Logf("fetchers=%2d hung=%d: first round %v, covered %3d/%d, rounds to cover all %d (%d seen in 40)", n, hung, r.firstRound, r.covered, simClusters-hung, r.roundsForAll, r.seen)
		}
	}
}

func TestFleetScaleChosenConcurrencyCoversTheFleet(t *testing.T) {
	r := measure(t, fleetFetchers, 0)

	assert.LessOrEqual(t, r.firstRound, fleetFetchTimeoutForTest)
	assert.Equal(t, simClusters, r.covered, "one refresh covers every cluster")
	assert.Equal(t, 1, r.roundsForAll)
}

func TestFleetScaleFewFetchersStillCoverInTurns(t *testing.T) {
	// A fleet too big for one round is covered by the next, not the same few each time.
	r := measure(t, 8, 8)

	assert.Equal(t, 6, r.roundsForAll)
}

func TestFleetScaleHungClustersDoNotStarveOthers(t *testing.T) {
	r := measure(t, fleetFetchers, 8)

	require.NotZero(t, r.roundsForAll, "the clusters that answer are all covered, in the end")
	assert.Equal(t, 1, r.roundsForAll, "clusters that hang cost their own places, not the others'")
}

const fleetFetchTimeoutForTest = fleetFetchTimeout + 100*time.Millisecond
