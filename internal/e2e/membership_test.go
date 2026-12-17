// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build e2e

package e2e_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/e2e"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The header names the fleet on its first line and counts its clusters on the
// second.
var (
	duoReady   = regexp.MustCompile(`duo \[RW\].*\n.*\b3/3 reachable`)
	adHocReady = regexp.MustCompile(`ad-hoc \[RW\].*\n.*\b3/3 reachable`)
)

// Members come and go one at a time, and the fleet that
// results is saved, listed, used and deleted by name.
func TestFleetMembership(t *testing.T) {
	t.Parallel()

	h := startFleet(t, e2e.Options{Cols: 120, Rows: 35})
	allReady(h)

	h.Type(":fleet\n")
	h.WaitFlash("No fleets saved", ":fleet save")

	h.Type(":pods\n")
	h.WaitFor("web-bravo-1")
	h.Type(":ctx -bravo\n")
	h.WaitFor("2/2 reachable")
	h.WaitFlash("Removed bravo")
	s := h.WaitGone("web-bravo")
	assert.NotContains(t, s, "web-bravo", "a removed member has no rows left")

	h.Type(":ctx +bravo\n")
	h.WaitFlash("Added bravo")
	h.WaitFor("web-bravo-1")
	allReady(h)

	h.Type(":ctx -zulu\n")
	h.WaitFlash("zulu")
	h.Never("the unknown context changed the fleet", func() bool {
		return !strings.Contains(h.Screen(), "3/3 reachable")
	}, time.Second)

	h.Type(":fleet save duo\n")
	h.WaitFor(duoReady)
	h.WaitFlash("Fleet duo saved")
	h.Type(":fleet\n")
	s = h.WaitFor("duo(*)")
	assert.Contains(t, s, "alpha, charlie, bravo", "the members are listed in their order")
	h.Golden("fleets_120x35")

	// Using a fleet from the list.
	h.Type(":ctx charlie\n")
	h.WaitGone("duo [RW]")
	// The switch is over once the cluster's own pods show: a command typed
	// before goes to the view the switch replaces.
	h.WaitFor("web-charlie-1")
	h.Type(":pods @fleet:duo\n")
	h.WaitFor(duoReady)
	h.WaitFor("web-bravo-1")

	h.Type(":fleet rm duo\n")
	h.WaitFor("Delete fleet \"duo\" from the config?")
	h.Press("Tab", "Enter")
	h.WaitGone("duo(*)")
	h.WaitFor(adHocReady)
}

// The @ argument of a command picks the clusters the command runs on, for that
// command and the ones after it.
func TestSelectors(t *testing.T) {
	t.Parallel()

	h := startFleet(t, e2e.Options{})
	allReady(h)

	h.Type(":pods @bravo\n")
	h.WaitGone("ad-hoc [RW]")
	s := h.WaitFor("web-bravo-3")
	require.NotContains(t, s, "ad-hoc [")
	assert.NotContains(t, s, "CLUSTER", "one cluster is not a fleet")
	assert.NotContains(t, s, "web-alpha-1")

	h.Type(":pods @alpha,charlie\n")
	h.WaitFor("2/2 reachable")
	s = h.WaitFor("web-charlie-1")
	assert.Contains(t, s, "web-alpha-1")
	assert.NotContains(t, s, "web-bravo-1")

	h.Type(":pods @+bravo\n")
	h.WaitFor("web-bravo-1")
	h.Type(":pods @-alpha\n")
	h.WaitGone("web-alpha-1")

	h.Type(":pods @fleet:nowhere\n")
	h.WaitFlash("nowhere")
	h.Type(":pods @*\n")
	h.WaitFor("web-alpha-1")
}
