// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pulseApp is an app with the three lines on screen, so the name shows.
func pulseApp(t *testing.T, animations bool) *App {
	t.Helper()
	e := newFleetApp(t, true, "alpha", "beta")
	e.dial(t)
	a := e.app
	a.Config.Bosun.UI.Headless = true
	a.Config.Bosun.UI.OneLine = false
	a.Config.Bosun.UI.Animations = animations
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.layout(ctx)
	t.Cleanup(a.slimHeader().Stop)
	main := a.Main.GetPrimitive("main").(*tview.Flex)
	_ = screenText(t, main, 200)
	// Frames are only asked for from an application that runs.
	a.SetRunning(true)
	t.Cleanup(func() { a.SetRunning(false) })

	return a
}

func fluttering(a *App) (ui.Pulse, bool) { return a.slimHeader().Fluttering() }

func TestWordmarkFlutterForAChangeOfTheUser(t *testing.T) {
	t.Run("a change that worked", func(t *testing.T) {
		a := pulseApp(t, true)
		_, errs := a.perRow("scale", []string{pathOf("alpha", "default/api")}, func(rowRef, string) error { return nil })
		require.Empty(t, errs)
		require.Eventually(t, func() bool { k, ok := fluttering(a); return ok && k == ui.PulseGood }, 5*time.Second, 5*time.Millisecond)
	})
	t.Run("a change that failed", func(t *testing.T) {
		a := pulseApp(t, true)
		_, errs := a.perRow("scale", []string{pathOf("alpha", "default/api")}, func(rowRef, string) error { return errors.New("no") })
		require.Len(t, errs, 1)
		require.Eventually(t, func() bool { k, ok := fluttering(a); return ok && k == ui.PulseError }, 5*time.Second, 5*time.Millisecond)
	})
	t.Run("a row that was refused did not try", func(t *testing.T) {
		a := pulseApp(t, true)
		_, errs := a.perRow("scale", []string{client.GroupFQN("default/api")}, func(rowRef, string) error { return nil })
		require.NotEmpty(t, errs)
		time.Sleep(50 * time.Millisecond)
		_, ok := fluttering(a)
		assert.False(t, ok)
	})
	t.Run("animations off", func(t *testing.T) {
		a := pulseApp(t, false)
		_, errs := a.perRow("scale", []string{pathOf("alpha", "default/api")}, func(rowRef, string) error { return nil })
		require.Empty(t, errs)
		time.Sleep(50 * time.Millisecond)
		_, ok := fluttering(a)
		assert.False(t, ok)
	})
}

func TestWordmarkStopsWhenTheHeaderIsToggledAway(t *testing.T) {
	a := pulseApp(t, true)
	a.slimHeader().Pulse(ui.PulseAttention)
	require.Eventually(t, func() bool { _, ok := fluttering(a); return ok }, 5*time.Second, 5*time.Millisecond)
	a.toggleHeader(true, true)
	_, ok := fluttering(a)
	assert.False(t, ok)
	a.slimHeader().Pulse(ui.PulseAttention)
	time.Sleep(30 * time.Millisecond)
	_, ok = fluttering(a)
	assert.False(t, ok, "not while another header is up")
}

func TestPanelTellsWhenATurnIsDone(t *testing.T) {
	var done int
	e := newPanelEnv(t, func(h *agentHost) { h.finished = func() { done++ } })
	e.emit(&agent.Event{Kind: agent.EventTurnStarted})
	e.emit(&agent.Event{Kind: agent.EventTurnEnded})
	assert.Equal(t, 1, done)

	// A turn the user stopped is not an answer.
	e.emit(&agent.Event{Kind: agent.EventTurnStarted})
	e.emit(&agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopCanceled})
	assert.Equal(t, 1, done)
}
