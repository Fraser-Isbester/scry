// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDegradedClusterWriteWarning(t *testing.T) {
	env := newRouteEnv(t)
	app := env.app

	rowBeta := pathOf(cB, "default/web")

	// Healthy cluster: no warning, confirmDegradedWrite runs immediately.
	assert.Empty(t, app.staleWriteWarnings(rowBeta))
	assert.Equal(t, "Delete pod default/web?", app.appendDegradedWarning("Delete pod default/web?", rowBeta))

	var confirmed bool
	var ran bool
	app.confirmFn = func(_, _ string, _ func()) { confirmed = true }
	app.confirmDegradedWrite("delete", []string{rowBeta}, func() { ran = true })
	assert.False(t, confirmed, "healthy cluster should not show degraded warning dialog")
	assert.True(t, ran, "healthy cluster write should run immediately")

	// Degrade beta (single check failure -> Stale).
	env.b.SetReachable(false)
	s, ok := app.fleet.Get(fleet.ClusterName(cB))
	require.True(t, ok)
	require.Equal(t, fleet.Stale, s.Check())

	warnings := app.staleWriteWarnings(rowBeta)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], `"beta"`)
	assert.Contains(t, warnings[0], "degraded")
	assert.Contains(t, warnings[0], "stale")

	msg := app.appendDegradedWarning("Delete pod default/web?", rowBeta)
	assert.Contains(t, msg, "Warning:")
	assert.Contains(t, msg, `"beta"`)

	// confirmDegradedWrite must prompt with the warning and only run ok when confirmed.
	var gotTitle, gotMsg string
	var proceed func()
	ran = false
	app.confirmFn = func(title, msg string, ok func()) {
		gotTitle = title
		gotMsg = msg
		proceed = ok
	}
	app.confirmDegradedWrite("delete", []string{rowBeta}, func() { ran = true })
	assert.Equal(t, "Degraded Cluster Warning", gotTitle)
	assert.Contains(t, gotMsg, `"beta"`)
	assert.Contains(t, gotMsg, "stale")
	assert.False(t, ran, "write must not run before user confirms")

	require.NotNil(t, proceed)
	proceed()
	assert.True(t, ran, "write runs once user confirms")
}
