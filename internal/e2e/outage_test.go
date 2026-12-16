// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build e2e

package e2e_test

import (
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/e2e"
	"github.com/stretchr/testify/assert"
)

// outageConfig refreshes fast, so that a view follows a cluster going down in
// seconds, and fails a cluster at its first failed health check.
const outageConfig = `bosun:
  skipLatestRevCheck: true
  refreshRate: 2
  maxConnRetry: 1
`

// down takes bravo away and waits for the fleet to know; up brings it back.
func down(h *e2e.Harness) {
	h.Cluster("bravo").SetReachable(false)
	h.WaitFor("2/3 reachable", time.Minute)
}

func up(h *e2e.Harness) {
	h.Cluster("bravo").SetReachable(true)
	h.WaitFor("3/3 reachable", time.Minute)
}

// The views of the mesh follow a cluster going down and coming back: traffic
// marks what it can't tell and names the cluster, drift leaves it out of the
// comparison and says so, and mesh keeps it on its list as offline. One
// outage serves all of them.
func TestMeshViewsWithAClusterDown(t *testing.T) {
	t.Parallel()

	h := startFleet(t, e2e.Options{Seed: seedMesh, Config: outageConfig})
	allReady(h)
	h.Type(":drift default\n")
	h.WaitFor("drift(default)[5/6]")
	h.WaitFor("/6 ready") // the nodes of every cluster are counted
	h.Golden("drift_200x50")

	down(h)
	s := h.WaitFor("[3/5 !bravo]")
	assert.NotContains(t, s, "web-bravo-1")
	h.WaitFor("/4 ready") // those of the cluster that is down are left out
	h.Golden("drift_down_200x50")

	h.Type(":traffic shop\n")
	h.WaitFor("traffic(shop)[1/3 !bravo]")
	s = h.WaitFor("ENDPOINTS") // the title comes a frame before the rows
	assert.Contains(t, s, "alpha|?|charlie", "what is not known is not shown as missing")
	assert.Contains(t, s, "3/3|?|0/1")
	h.WaitFor("/4 ready") // those of the cluster that is down are left out
	h.Golden("traffic_down_200x50")

	h.Type(":mesh\n")
	h.WaitFor("mesh(all)[3]")
	s = h.WaitGone("net-bravo")
	assert.Regexp(t, `bravo\s+offline`, s)
	assert.Contains(t, s, "net-alpha")

	up(h)
	h.WaitFor("net-bravo")
	h.Type(":traffic shop\n")
	h.WaitFor("traffic(shop)[2/3]")
	h.WaitFor("3/3|2/3|0/1")
	h.Type(":drift default\n")
	h.WaitFor("drift(default)[5/6]")
	h.WaitFor("web-bravo-1")
}
