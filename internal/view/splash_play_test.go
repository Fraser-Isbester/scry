// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStepSplashUncoversMainThenLeaves(t *testing.T) {
	a := newSplashApp(t, false)
	require.True(t, a.Config.Bosun.HasAnimations())
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	a.splash.SetRect(0, 0, 80, 24)

	mainSeen := func() bool {
		a.Main.HidePage("splash")
		defer a.Main.ShowPage("splash")

		return currentPage(a) == "main"
	}
	a.splash.Draw(screen)
	assert.False(t, a.stepSplash())
	assert.False(t, mainSeen(), "nothing beneath the water")

	assert.Eventually(t, func() bool {
		a.splash.Draw(screen)

		return !a.stepSplash() && mainSeen()
	}, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, "splash", currentPage(a), "the splash stays in front while the ring grows")
	assert.True(t, a.splashUp, "a key still skips it")

	assert.Eventually(t, func() bool {
		a.splash.Draw(screen)

		return a.stepSplash()
	}, 10*time.Second, 10*time.Millisecond)
	assert.Equal(t, "main", currentPage(a))
	assert.False(t, a.splashUp)
}

func TestStepSplashAfterSkip(t *testing.T) {
	a := newSplashApp(t, false)
	a.keyboard(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	assert.True(t, a.stepSplash())
	assert.Equal(t, "main", currentPage(a))
}

func TestSplashStillWithoutAnimations(t *testing.T) {
	a := NewApp(mock.NewMockConfig(t))
	a.Config.Bosun.UI.Splashless, a.Config.Bosun.UI.Animations = false, false
	a.layout(t.Context())
	assert.True(t, a.splash.Revealed(), "nothing to play")
}

func TestDriveSplash(t *testing.T) {
	serve := func(f func()) { f() }
	uu := map[string]struct {
		limit    time.Duration
		update   func(func())
		overAt   int32
		steps    int32
		finishes int32
	}{
		"plays":   {limit: time.Minute, update: serve, overAt: 3, steps: 3},
		"stuck":   {limit: 50 * time.Millisecond, update: func(func()) {}, overAt: 1, finishes: 1},
		"endless": {limit: 50 * time.Millisecond, update: serve, overAt: 1 << 30, steps: -1, finishes: 1},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			var steps, finishes, updates atomic.Int32
			driveSplash(make(chan struct{}), time.Millisecond, u.limit,
				func(f func()) { updates.Add(1); u.update(f) },
				func() bool { return steps.Add(1) >= u.overAt },
				func() { finishes.Add(1) })
			if u.steps >= 0 {
				assert.Equal(t, u.steps, steps.Load())
			}
			if k == "stuck" {
				assert.Equal(t, int32(1), updates.Load(), "one step in flight")
			}
			assert.Equal(t, u.finishes, finishes.Load())
		})
	}
}

func TestDriveSplashStops(t *testing.T) {
	stop := make(chan struct{})
	close(stop)
	driveSplash(stop, time.Hour, time.Hour, func(func()) {}, func() bool { return false },
		func() { t.Error("finished after stop") })
}
