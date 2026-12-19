// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/model"
	runewidth "github.com/mattn/go-runewidth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeClock is a clock that only moves when the test moves it.
type fakeClock struct {
	mx     sync.Mutex
	now    time.Time
	every  chan time.Time
	afters []time.Duration
	after  chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{
		now:   time.Unix(1000, 0),
		every: make(chan time.Time, 1),
		after: make(chan time.Time, 1),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mx.Lock()
	defer c.mx.Unlock()

	return c.now
}

func (c *fakeClock) After(d time.Duration) (tick <-chan time.Time, stop func()) {
	c.mx.Lock()
	defer c.mx.Unlock()
	c.afters = append(c.afters, d)

	return c.after, func() {}
}

func (c *fakeClock) Every(time.Duration) (tick <-chan time.Time, stop func()) {
	return c.every, func() {}
}

// step moves the clock by d and sends one tick.
func (c *fakeClock) step(d time.Duration) {
	c.mx.Lock()
	c.now = c.now.Add(d)
	now := c.now
	c.mx.Unlock()
	c.every <- now
}

func (c *fakeClock) waits() []time.Duration {
	c.mx.Lock()
	defer c.mx.Unlock()

	return append([]time.Duration(nil), c.afters...)
}

// fire ends the wait of After, as if its time had come.
func (c *fakeClock) fire() {
	c.mx.Lock()
	c.now = c.now.Add(pulseGap)
	now := c.now
	c.mx.Unlock()
	c.after <- now
}

// countApp counts the redraws asked for.
type countApp struct{ draws atomic.Int64 }

func (a *countApp) QueueUpdateDraw(func()) { a.draws.Add(1) }
func (*countApp) IsRunning() bool          { return true }

func newTestPulse(on *atomic.Bool) (*wordmarkPulse, *fakeClock, *countApp) {
	app := &countApp{}
	clk := newFakeClock()
	n := 0
	w := newWordmarkPulse(app, on.Load)
	w.clock = clk
	// A fixed sequence, so frames are the same on every run.
	w.rnd = func(k int) int { n++; return n % k }

	return w, clk, app
}

func wantOn() *atomic.Bool {
	on := &atomic.Bool{}
	on.Store(true)

	return on
}

func running(w *wordmarkPulse) bool {
	_, _, ok := w.Frame()

	return ok
}

func gone(t *testing.T, w *wordmarkPulse) {
	t.Helper()
	done := make(chan struct{})
	go func() { w.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the animation goroutine is still alive")
	}
}

func TestPulseFlutterThenSettle(t *testing.T) {
	w, clk, app := newTestPulse(wantOn())
	w.Trigger(PulseError)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)

	var frames []string
	var kinds []Pulse
	for e := time.Duration(0); running(w); e += pulseFrame {
		cells, k, _ := w.Frame()
		frames, kinds = append(frames, cells), append(kinds, k)
		clk.step(pulseFrame)
		// The next frame, or the end.
		require.Eventually(t, func() bool {
			c, _, ok := w.Frame()
			return !ok || c != cells || len(frames) > 20
		}, 5*time.Second, time.Millisecond)
	}
	require.Less(t, len(frames), 20, "the run must end")
	assert.GreaterOrEqual(t, len(frames), 8, "about 13 frames a second for 650ms")
	for i, f := range frames {
		assert.Equal(t, len(WordmarkText), runewidth.StringWidth(f), "frame %d %q keeps the width", i, f)
		assert.Equal(t, PulseError, kinds[i])
		assert.False(t, strings.ContainsAny(f, "[]"), "no tag in %q", f)
	}
	assert.NotEqual(t, WordmarkText, frames[0], "it starts scrambled")
	// Letters settle from the left, never back to a glyph.
	for i := range WordmarkText {
		settled := false
		for _, f := range frames {
			isLetter := f[i] == WordmarkText[i]
			if settled {
				assert.True(t, isLetter, "letter %d was back and got lost in %q", i, f)
			}
			settled = settled || isLetter
		}
	}
	assert.GreaterOrEqual(t, app.draws.Load(), int64(len(frames)), "each frame is drawn")
}

func TestPulseIdleDoesNothing(t *testing.T) {
	on := wantOn()
	w, clk, app := newTestPulse(on)
	assert.False(t, running(w))
	assert.Zero(t, app.draws.Load())
	assert.Empty(t, clk.waits())
	gone(t, w)

	// And after a run, once it is over.
	w.Trigger(PulseGood)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	clk.step(pulseFor)
	require.Eventually(t, func() bool { return !running(w) }, 5*time.Second, time.Millisecond)
	gone(t, w)
	n := app.draws.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, n, app.draws.Load(), "no redraw when idle")
	assert.Empty(t, clk.waits(), "no timer when idle")
}

func TestPulseBurstIsOneRunWithTheWorstEvent(t *testing.T) {
	w, clk, _ := newTestPulse(wantOn())
	w.Trigger(PulseGood)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	// A burst while it runs.
	w.Trigger(PulseError)
	w.Trigger(PulseAttention)
	w.Trigger(PulseGood)
	clk.step(pulseFor)
	require.Eventually(t, func() bool { return len(clk.waits()) == 1 }, 5*time.Second, time.Millisecond)
	assert.False(t, running(w), "no second run before the gap is over")
	assert.InDelta(t, float64(pulseGap), float64(clk.waits()[0]), float64(time.Millisecond))

	clk.fire()
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	_, k, _ := w.Frame()
	assert.Equal(t, PulseError, k, "the most severe wins")
	clk.step(pulseFor)
	require.Eventually(t, func() bool { return !running(w) }, 5*time.Second, time.Millisecond)
	// Nothing was left: it ends.
	gone(t, w)
	assert.Len(t, clk.waits(), 1)
}

func TestPulseOffWhenNotWanted(t *testing.T) {
	on := &atomic.Bool{}
	w, clk, app := newTestPulse(on)
	w.Trigger(PulseError)
	assert.False(t, w.active, "no goroutine")
	gone(t, w)
	assert.Zero(t, app.draws.Load())
	assert.Empty(t, clk.waits())

	// Gone from screen while it waited for the gap.
	on.Store(true)
	w.Trigger(PulseGood)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	w.Trigger(PulseError)
	clk.step(pulseFor)
	require.Eventually(t, func() bool { return len(clk.waits()) == 1 }, 5*time.Second, time.Millisecond)
	on.Store(false)
	clk.fire()
	gone(t, w)
	assert.False(t, running(w), "what waited is dropped, not shown later")
}

func TestPulseStopEndsTheGoroutine(t *testing.T) {
	w, _, _ := newTestPulse(wantOn())
	w.Trigger(PulseAttention)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	w.Stop()
	assert.False(t, running(w))
	gone(t, w)

	// It starts again for a later event.
	w.Trigger(PulseGood)
	require.Eventually(t, func() bool { return running(w) }, 5*time.Second, time.Millisecond)
	w.Stop()
	gone(t, w)
}

// stoppedApp is an application that has quit.
type stoppedApp struct{ countApp }

func (*stoppedApp) IsRunning() bool { return false }

func TestPulseEndsWhenTheAppQuits(t *testing.T) {
	app := &stoppedApp{}
	w := newWordmarkPulse(app, wantOn().Load)
	w.clock = newFakeClock()
	w.Trigger(PulseError)
	gone(t, w)
	assert.Zero(t, app.draws.Load(), "nothing is drawn on a stopped app")
	assert.False(t, running(w))
}

// ------------------------------------------------------------------ header

func fleetMeta(states map[string]fleet.Health) *model.ClusterMeta {
	f := &model.FleetMeta{Name: "f"}
	for _, n := range []string{"a", "b", "c"} {
		if h, ok := states[n]; ok {
			f.Members = append(f.Members, model.FleetMember{Name: n, Health: h})
		}
	}

	return &model.ClusterMeta{Fleet: f}
}

func TestHeaderReachEvents(t *testing.T) {
	h := NewHeader(nil, config.NewStyles(), func() HeaderData { return HeaderData{} })
	see := func(s map[string]fleet.Health) Pulse {
		h.mx.Lock()
		defer h.mx.Unlock()

		return h.noteReach(fleetMeta(s))
	}
	// Start up: connecting, syncing, live. Not an event.
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Connecting, "b": fleet.Connecting}))
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Syncing, "b": fleet.Offline}))
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Live, "b": fleet.Offline}))
	// b was never up: it comes up, and that is its first connection.
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Live, "b": fleet.Live}))
	// Ordinary updates.
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Live, "b": fleet.Live}))
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Stale, "b": fleet.Live}))
	// a goes offline.
	assert.Equal(t, PulseError, see(map[string]fleet.Health{"a": fleet.Offline, "b": fleet.Live}))
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Offline, "b": fleet.Live}), "once")
	// a comes back, through syncing.
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Syncing, "b": fleet.Live}))
	assert.Equal(t, PulseGood, see(map[string]fleet.Health{"a": fleet.Live, "b": fleet.Live}))
	// Gone and back at once: the worse comes first.
	assert.Equal(t, PulseError, see(map[string]fleet.Health{"a": fleet.Offline, "b": fleet.Live}))
	assert.Equal(t, PulseGood, see(map[string]fleet.Health{"a": fleet.Live, "b": fleet.Live}))
	// A cluster that is not in the fleet any more is forgotten, not offline.
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"b": fleet.Live}))
	assert.Equal(t, PulseNone, see(map[string]fleet.Health{"a": fleet.Offline, "b": fleet.Live}), "new to the header")
}

func TestHeaderReachSingleCluster(t *testing.T) {
	h := NewHeader(nil, config.NewStyles(), func() HeaderData { return HeaderData{} })
	see := func(ctx string, s fleet.Health) Pulse {
		h.mx.Lock()
		defer h.mx.Unlock()

		return h.noteReach(&model.ClusterMeta{Context: ctx, State: s})
	}
	assert.Equal(t, PulseNone, see("x", fleet.Live))
	assert.Equal(t, PulseError, see("x", fleet.Offline))
	assert.Equal(t, PulseGood, see("x", fleet.Live))
	// Another context is another cluster.
	assert.Equal(t, PulseNone, see("y", fleet.Offline))
	assert.Equal(t, PulseNone, see("x", fleet.Live))
}

func animatedHeader(on bool) (*Header, *fakeClock, *countApp) {
	app := &countApp{}
	h := NewHeader(app, config.NewStyles(), func() HeaderData { return HeaderData{} })
	clk := newFakeClock()
	h.pulse.clock = clk
	h.animations = func() bool { return on }
	h.markOn.Store(true)

	return h, clk, app
}

func TestHeaderPulseColours(t *testing.T) {
	st := config.NewStyles().Frame().Status
	for k, want := range map[Pulse]string{
		PulseError:     st.ErrorColor.String(),
		PulseAttention: st.PendingColor.String(),
		PulseGood:      st.NewColor.String(),
	} {
		h, _, _ := animatedHeader(true)
		assert.Equal(t, h.plainWordmark(), h.wordmark(), "normal before")
		h.Pulse(k)
		require.Eventually(t, func() bool { return running(h.pulse) }, 5*time.Second, time.Millisecond)
		got := h.wordmark()
		assert.True(t, strings.HasPrefix(got, "["+want+"::b]"), "kind %d: %q", k, got)
		assert.Equal(t, len(WordmarkText), textWidth(got))
		h.Stop()
		gone(t, h.pulse)
		assert.Equal(t, h.plainWordmark(), h.wordmark(), "normal after")
	}
}

func TestHeaderAnimationsOff(t *testing.T) {
	h, clk, app := animatedHeader(false)
	h.Pulse(PulseError)
	assert.False(t, h.pulse.active)
	assert.Zero(t, app.draws.Load())
	assert.Empty(t, clk.waits())

	// No setting at all is no animation either.
	h2 := NewHeader(&countApp{}, config.NewStyles(), func() HeaderData { return HeaderData{} })
	h2.markOn.Store(true)
	h2.Pulse(PulseError)
	assert.False(t, h2.pulse.active)
}

func TestHeaderHiddenOrWithoutRoomForTheName(t *testing.T) {
	h, _, _ := animatedHeader(true)
	h.SetShown(false)
	h.Pulse(PulseError)
	assert.False(t, h.pulse.active, "a header that is not on screen does not flutter")

	h.SetShown(true)
	h.Pulse(PulseGood)
	require.Eventually(t, func() bool { return running(h.pulse) }, 5*time.Second, time.Millisecond)
	h.SetShown(false)
	assert.False(t, running(h.pulse), "toggling the header away ends the run")
	gone(t, h.pulse)

	h.SetShown(true)
	h.markOn.Store(false)
	h.Pulse(PulseGood)
	assert.False(t, h.pulse.active, "no room for the name: nothing to animate")
}

func TestHeaderDrawTellsIfTheNameShows(t *testing.T) {
	h, _, _ := animatedHeader(true)
	h.markOn.Store(false)
	_ = h.Lines(200)
	lines, d := h.lines(200)
	assert.True(t, strings.HasSuffix(lines[0], d.Wordmark))
	narrow, d2 := h.lines(10)
	assert.False(t, strings.HasSuffix(narrow[0], d2.Wordmark), "no name on a narrow screen")
}
