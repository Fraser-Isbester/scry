// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEachPreservesOrderAndIsolatesFailures(t *testing.T) {
	members := []string{"alpha", "beta", "gamma", "delta"}
	errBoom := errors.New("boom")

	results := fleet.Each(context.Background(), members, fleet.EachOptions{
		Concurrency: 2,
		Timeout:     200 * time.Millisecond,
	}, func(ctx context.Context, m string) (string, error) {
		switch m {
		case "beta":
			return "", errBoom
		case "gamma":
			<-ctx.Done()
			return "", ctx.Err()
		default:
			return "ok:" + m, nil
		}
	})

	require.Len(t, results, 4)
	assert.Equal(t, "alpha", results[0].Member)
	assert.Equal(t, "ok:alpha", results[0].Value)
	require.NoError(t, results[0].Err)
	assert.False(t, results[0].TimedOut)

	assert.Equal(t, "beta", results[1].Member)
	require.ErrorIs(t, results[1].Err, errBoom)
	assert.False(t, results[1].TimedOut)

	assert.Equal(t, "gamma", results[2].Member)
	require.ErrorIs(t, results[2].Err, context.DeadlineExceeded)
	assert.True(t, results[2].TimedOut)

	assert.Equal(t, "delta", results[3].Member)
	assert.Equal(t, "ok:delta", results[3].Value)
	require.NoError(t, results[3].Err)
}

func TestEachBoundsConcurrency(t *testing.T) {
	members := make([]int, 12)
	for i := range members {
		members[i] = i
	}

	var cur, peak atomic.Int32
	results := fleet.Each(context.Background(), members, fleet.EachOptions{
		Concurrency: 3,
		Timeout:     time.Second,
	}, func(_ context.Context, m int) (int, error) {
		n := cur.Add(1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		cur.Add(-1)
		return m * 2, nil
	})

	require.Len(t, results, 12)
	assert.LessOrEqual(t, peak.Load(), int32(3))
	for i, r := range results {
		assert.Equal(t, i*2, r.Value)
		require.NoError(t, r.Err)
	}
}

func TestEachEmptyAndCancelledContext(t *testing.T) {
	assert.Nil(t, fleet.Each[string, int](context.Background(), nil, fleet.EachOptions{}, func(_ context.Context, _ string) (int, error) {
		return 0, nil
	}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var called atomic.Int32
	results := fleet.Each(ctx, []string{"a", "b"}, fleet.EachOptions{}, func(_ context.Context, _ string) (int, error) {
		called.Add(1)
		return 1, nil
	})
	require.Len(t, results, 2)
	assert.Zero(t, called.Load())
	for _, r := range results {
		require.ErrorIs(t, r.Err, context.Canceled)
		assert.False(t, r.TimedOut)
	}
}

func TestFleetSnapshotNilAndEmpty(t *testing.T) {
	var nilFleet *fleet.Fleet
	assert.Nil(t, nilFleet.Snapshot())

	f := fleet.New(nil, fleet.Options{})
	defer f.Close()
	assert.Empty(t, f.Snapshot())
}
