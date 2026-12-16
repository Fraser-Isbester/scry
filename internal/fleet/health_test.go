// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet_test

import (
	"sync"
	"testing"

	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/stretchr/testify/assert"
)

func TestHealthTracker(t *testing.T) {
	type step struct {
		ok      bool
		state   fleet.Health
		changed bool
	}
	uu := map[string]struct {
		failAfter int
		steps     []step
	}{
		"connecting-ready": {3, []step{{true, fleet.Live, true}, {true, fleet.Live, false}}},
		"ready-degraded-failed": {3, []step{
			{true, fleet.Live, true},
			{false, fleet.Stale, true},
			{false, fleet.Stale, false},
			{false, fleet.Offline, true},
			{false, fleet.Offline, false},
		}},
		"connecting-degraded": {3, []step{{false, fleet.Stale, true}}},
		"failed-ready":        {2, []step{{false, fleet.Stale, true}, {false, fleet.Offline, true}, {true, fleet.Live, true}}},
		"counter-reset": {2, []step{
			{false, fleet.Stale, true},
			{true, fleet.Live, true},
			{false, fleet.Stale, true},
			{true, fleet.Live, true},
		}},
		"degraded-ready": {3, []step{{false, fleet.Stale, true}, {true, fleet.Live, true}}},
		"fail-after-one": {1, []step{{false, fleet.Offline, true}}},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			h := fleet.NewHealthTracker(u.failAfter)
			assert.Equal(t, fleet.Connecting, h.State())
			for i, s := range u.steps {
				st, ch := h.Observe(s.ok)
				assert.Equal(t, s.state, st, "step %d", i)
				assert.Equal(t, s.changed, ch, "step %d", i)
				assert.Equal(t, s.state, h.State(), "step %d", i)
			}
		})
	}
}

func TestHealthString(t *testing.T) {
	assert.Equal(t, "connecting", fleet.Connecting.String())
	assert.Equal(t, "syncing", fleet.Syncing.String())
	assert.Equal(t, "live", fleet.Live.String())
	assert.Equal(t, "live", fleet.Live.String())
	assert.Equal(t, "stale", fleet.Stale.String())
	assert.Equal(t, "stale", fleet.Stale.String())
	assert.Equal(t, "offline", fleet.Offline.String())
	assert.Equal(t, "offline", fleet.Offline.String())
}

func TestHealthTrackerConcurrent(t *testing.T) {
	h := fleet.NewHealthTracker(5)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 200 {
				h.Observe((i+j)%3 != 0)
				_ = h.State()
			}
		}()
	}
	wg.Wait()
	st, _ := h.Observe(true)
	assert.Equal(t, fleet.Live, st)
}

func TestHealthTrackerFail(t *testing.T) {
	h := fleet.NewHealthTracker(5)
	h.Fail()
	assert.Equal(t, fleet.Offline, h.State())
	assert.GreaterOrEqual(t, h.Failures(), 5)

	st, ch := h.Observe(true)
	assert.Equal(t, fleet.Live, st)
	assert.True(t, ch)
	assert.Zero(t, h.Failures())
}
