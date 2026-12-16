// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build e2e

package e2e_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/e2e"
	"github.com/stretchr/testify/assert"
)

func TestNormalizeHidesTheRateOfChanges(t *testing.T) {
	a := e2e.Normalize("prod  3/3 reachable  2/2 nodes          ⇣ quiet\n")
	assert.Equal(t, a, e2e.Normalize("prod  3/3 reachable  2/2 nodes     ⇣ 0.4/s live\n"))
	assert.Equal(t, a, e2e.Normalize("prod  3/3 reachable  2/2 nodes       ⇣ 12/s live\n"))
	assert.Contains(t, a, "2/2 nodes  ⇣ ~in")

	// A feed that is not reached is not quiet.
	stale := e2e.Normalize("prod  3/3 reachable  2/2 nodes          ⇣ stale\n")
	assert.NotEqual(t, a, stale)
	// Nor is a missing one.
	assert.NotEqual(t, a, e2e.Normalize("prod  3/3 reachable  2/2 nodes\n"))
	assert.NotEqual(t, a, e2e.Normalize("prod  3/3 reachable  2/2 nodes          ⇣ 9 live\n"), "other words count")
}
