// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"
)

// Pulse is the kind of event the wordmark flutters for. A greater one is the
// more severe: it wins over the others waiting for their turn.
type Pulse int

const (
	// PulseNone is no event.
	PulseNone Pulse = iota
	// PulseGood is something that worked: a cluster back, a change made.
	PulseGood
	// PulseAttention is something that needs the user: an approval.
	PulseAttention
	// PulseError is something broken: a cluster gone, a change that failed.
	PulseError
)

const (
	// pulseFor is how long a run lasts, from the first scramble to the last
	// letter settled.
	pulseFor = 650 * time.Millisecond
	// pulseFrame is the time between two scrambles, about 13 a second.
	pulseFrame = 75 * time.Millisecond
	// pulseGap is the quiet time kept after a run, so a burst of events is one
	// run and a large fleet does not flutter without end.
	pulseGap = 4 * time.Second
	// settleFrom and settleStep set when each letter, from the left, is back:
	// the last of the five at pulseFor.
	settleFrom = 400 * time.Millisecond
	settleStep = 62 * time.Millisecond
)

// scrambleGlyphs are the characters that flutter through the name. All are one
// column wide in every terminal, and none can be taken for a color tag.
const scrambleGlyphs = "#%&$@*+=?/<>~^!|:;"

// pulseClock is the time of the animation. Tests replace it.
type pulseClock interface {
	Now() time.Time
	// After calls for one tick after d; stop gives it up.
	After(d time.Duration) (<-chan time.Time, func())
	// Every calls for a tick each d; stop gives it up.
	Every(d time.Duration) (<-chan time.Time, func())
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) After(d time.Duration) (tick <-chan time.Time, stop func()) {
	t := time.NewTimer(d)

	return t.C, func() { t.Stop() }
}

func (realClock) Every(d time.Duration) (tick <-chan time.Time, stop func()) {
	t := time.NewTicker(d)

	return t.C, t.Stop
}

// wordmarkPulse runs the flutter of the wordmark. Nothing runs while no event
// is waiting: there is no timer, no goroutine and no redraw when idle.
type wordmarkPulse struct {
	app   HeaderApp
	clock pulseClock
	// rnd returns a number in [0, n).
	rnd func(n int) int
	// enabled tells if a run is wanted at all: animations on, the header on
	// screen with its name showing.
	enabled func() bool

	mx      sync.Mutex
	pending Pulse
	active  bool // the goroutine is alive
	running bool
	kind    Pulse
	start   time.Time
	next    time.Time // the earliest start of the next run
	cells   [len(WordmarkText)]rune
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func newWordmarkPulse(app HeaderApp, enabled func() bool) *wordmarkPulse {
	return &wordmarkPulse{
		app:     app,
		clock:   realClock{},
		rnd:     rand.IntN,
		enabled: enabled,
	}
}

// Trigger asks for a run for an event. It is safe from any goroutine, and
// never waits for the screen.
func (w *wordmarkPulse) Trigger(k Pulse) {
	if k == PulseNone || w.enabled == nil || !w.enabled() {
		return
	}
	w.mx.Lock()
	defer w.mx.Unlock()
	w.pending = max(w.pending, k)
	if w.active {
		return
	}
	w.active = true
	var ctx context.Context
	ctx, w.cancel = context.WithCancel(context.Background())
	w.wg.Add(1)
	go w.loop(ctx)
}

// Stop ends the run and forgets what waits. It does not wait for the goroutine,
// which may be waiting for the UI goroutine this is called from.
func (w *wordmarkPulse) Stop() {
	w.mx.Lock()
	defer w.mx.Unlock()
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	w.active, w.running, w.pending = false, false, PulseNone
}

// Frame is what the wordmark is now: the letters and the kind, if a run is on.
func (w *wordmarkPulse) Frame() (cells string, k Pulse, ok bool) {
	w.mx.Lock()
	defer w.mx.Unlock()
	if !w.running {
		return "", PulseNone, false
	}

	return string(w.cells[:]), w.kind, true
}

func (w *wordmarkPulse) loop(ctx context.Context) {
	defer w.wg.Done()
	for {
		w.mx.Lock()
		if ctx.Err() != nil {
			w.mx.Unlock()

			return
		}
		if w.pending == PulseNone {
			w.active = false
			w.mx.Unlock()

			return
		}
		wait := w.next.Sub(w.clock.Now())
		w.mx.Unlock()

		if wait > 0 && !w.sleep(ctx, wait) {
			return
		}
		if !w.enabled() {
			// The name is not in sight: there is nothing to show it on.
			w.mx.Lock()
			if ctx.Err() == nil {
				w.active, w.pending = false, PulseNone
			}
			w.mx.Unlock()

			return
		}
		if !w.run(ctx) {
			return
		}
	}
}

func (w *wordmarkPulse) sleep(ctx context.Context, d time.Duration) bool {
	ch, stop := w.clock.After(d)
	defer stop()
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

// run shows one flutter, for the worst of the events waiting. It reports false
// if it was stopped.
func (w *wordmarkPulse) run(ctx context.Context) bool {
	ticks, stop := w.clock.Every(pulseFrame)
	defer stop()

	w.mx.Lock()
	if ctx.Err() != nil {
		w.mx.Unlock()

		return false
	}
	w.kind, w.pending = w.pending, PulseNone
	w.start = w.clock.Now()
	w.running = true
	w.scramble(0)
	w.mx.Unlock()

	for {
		if !w.draw(ctx) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticks:
		}
		w.mx.Lock()
		if ctx.Err() != nil {
			w.mx.Unlock()

			return false
		}
		now := w.clock.Now()
		if e := now.Sub(w.start); e < pulseFor {
			w.scramble(e)
			w.mx.Unlock()

			continue
		}
		w.running = false
		w.next = now.Add(pulseGap)
		w.mx.Unlock()

		return w.draw(ctx)
	}
}

// scramble sets the letters for e into the run: a letter that is not yet back
// is any glyph. The caller holds mx.
func (w *wordmarkPulse) scramble(e time.Duration) {
	glyphs := []rune(scrambleGlyphs)
	for i, r := range WordmarkText {
		if e >= settleFrom+time.Duration(i)*settleStep {
			w.cells[i] = r

			continue
		}
		w.cells[i] = glyphs[w.rnd(len(glyphs))]
	}
}

// draw asks for a redraw on the UI goroutine. It reports false if the run is
// over: stopped, or the application is.
func (w *wordmarkPulse) draw(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	if w.app == nil {
		return true
	}
	if !w.app.IsRunning() {
		w.Stop()

		return false
	}
	w.app.QueueUpdateDraw(func() {})

	return true
}
