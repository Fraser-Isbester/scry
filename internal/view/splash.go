// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"sync/atomic"
	"time"

	"github.com/fraser-isbester/bosun/internal/ui"
)

const (
	// splashDelay is how long a splash without animations stays.
	splashDelay = 1 * time.Second
	// splashTick is the time between two frames, about 30 a second.
	splashTick = 33 * time.Millisecond
	// splashGrace is how long past the animation the main page shows regardless:
	// the animation starts at the first draw, which waits for the event loop.
	splashGrace = 5 * time.Second
)

// playSplash shows the main page once the splash is over, or at once without
// one. A key may have skipped the splash by then: dismissSplash is a no-op, so a
// late timer never switches pages or takes focus.
func (a *App) playSplash(stop <-chan struct{}) {
	dismiss := func() { a.QueueUpdateDraw(a.dismissSplash) }
	switch {
	case a.Config.Bosun.IsSplashless():
		dismiss()
	case !a.Config.Bosun.HasAnimations():
		select {
		case <-stop:
		case <-time.After(splashDelay):
			dismiss()
		}
	default:
		driveSplash(stop, splashTick, ui.SplashAnimation+splashGrace, a.QueueUpdateDraw, a.stepSplash, dismiss)
	}
}

// stepSplash moves the splash on from what its last draw showed, and tells if it
// is over. It runs on the UI goroutine.
func (a *App) stepSplash() bool {
	switch {
	case !a.splashUp:
		return true
	case a.splash.Revealed():
		a.dismissSplash()

		return true
	case a.splash.Settled():
		// The splash stays in front: it is drawn over the main page, but for
		// what the ring has uncovered.
		a.Main.ShowPage("main")
		a.splash.Reveal()
	}

	return false
}

// driveSplash runs step with a redraw at every tick until it tells that the
// splash is over. It gives up and calls finish at the limit, so startup always
// reaches the main page, and returns when stop closes.
//
// At most one step waits for the UI goroutine: the event loop starts late and can
// be busy, and steps would pile up behind it.
func driveSplash(stop <-chan struct{}, tick, limit time.Duration, update func(func()), step func() bool, finish func()) {
	var pending, over atomic.Bool
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	for !over.Load() {
		select {
		case <-stop:
			return
		case <-timeout.C:
			finish()

			return
		case <-ticker.C:
			if pending.CompareAndSwap(false, true) {
				update(func() {
					over.Store(step())
					pending.Store(false)
				})
			}
		}
	}
}
