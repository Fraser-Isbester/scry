// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
)

const (
	// headerMessageFor is how long a message stays over the keys.
	headerMessageFor = 5 * time.Second
	// WordmarkText is the name drawn at the right edge of the first line.
	WordmarkText = "BOSUN"
)

// HeaderApp is what the header needs of the application.
type HeaderApp interface {
	QueueUpdateDraw(func())
	IsRunning() bool
}

// Header is the three lines at the top of the screen: where the user is, how
// the clusters are, and which keys to press. It takes the same room whatever
// the number of clusters.
type Header struct {
	*tview.Box

	app    HeaderApp
	styles *config.Styles
	// source tells what only the app knows, at every draw: the namespace, the
	// keys, the agent. It runs on the UI goroutine.
	source func() HeaderData
	// accessOf tells the access of the clusters a meta describes. It may read
	// the configuration of each, so it is never run while drawing.
	accessOf func(*model.ClusterMeta) Access

	mx     sync.RWMutex
	meta   *model.ClusterMeta
	access Access
	msg    string
	color  string
	cancel context.CancelFunc
	// wordmark returns the tagged text of the name at the right edge, five
	// columns wide. It is the one place to change to draw it differently.
	wordmark func() string

	// pulse flutters the wordmark when something notable happens.
	pulse *wordmarkPulse
	// animations tells if the user wants animations, read at each event.
	animations func() bool
	// hidden is set while another header is on screen. markOn is set by Draw
	// when the last drawn first line had room for the wordmark.
	hidden, markOn atomic.Bool
	// reach is what each member was last seen as, to tell a change of reach.
	reach map[string]reachSeen
}

// reachSeen is what the header knows of a cluster: if it has been live, which
// makes a first connection no event, and if it is down since.
type reachSeen struct {
	live, down bool
}

// NewHeader returns a header. source tells what the app knows.
func NewHeader(app HeaderApp, styles *config.Styles, source func() HeaderData) *Header {
	h := Header{
		Box:    tview.NewBox(),
		app:    app,
		styles: styles,
		source: source,
	}
	h.wordmark = h.pulsedWordmark
	h.pulse = newWordmarkPulse(app, h.pulseWanted)
	h.SetBorderPadding(0, 0, 1, 1)
	h.SetBackgroundColor(styles.BgColor())
	styles.AddListener(&h)

	return &h
}

// SetAccessFn sets how the access of the clusters is told.
func (h *Header) SetAccessFn(f func(*model.ClusterMeta) Access) {
	h.accessOf = f
}

// SetAnimations sets how the header tells if animations are wanted. Without
// it there are none.
func (h *Header) SetAnimations(f func() bool) { h.animations = f }

// SetShown tells the header if it is the one on screen. A run is dropped when
// it is not, and none starts.
func (h *Header) SetShown(shown bool) {
	h.hidden.Store(!shown)
	if !shown {
		h.pulse.Stop()
	}
}

// Stop ends the animation. The header is not used to flutter after it.
func (h *Header) Stop() { h.pulse.Stop() }

// Pulse flutters the wordmark for an event, if it is on screen and animations
// are on. It may be called from any goroutine and never waits.
func (h *Header) Pulse(k Pulse) { h.pulse.Trigger(k) }

// Fluttering tells if the wordmark is scrambled now, and for which kind of
// event.
func (h *Header) Fluttering() (Pulse, bool) {
	_, k, ok := h.pulse.Frame()

	return k, ok
}

func (h *Header) pulseWanted() bool {
	return h.animations != nil && h.animations() && !h.hidden.Load() && h.markOn.Load()
}

// pulsedWordmark is the name, scrambled in the color of the event while a run
// is on.
func (h *Header) pulsedWordmark() string {
	cells, k, ok := h.pulse.Frame()
	if !ok {
		return h.plainWordmark()
	}
	st := h.styles.Frame().Status
	color := st.NewColor
	switch k {
	case PulseError:
		color = st.ErrorColor
	case PulseAttention:
		color = st.PendingColor
	case PulseNone, PulseGood:
	}

	return tagged(color.String(), "b", cells)
}

// plainWordmark is the name, as the logo is colored.
func (h *Header) plainWordmark() string {
	return tagged(h.styles.Body().LogoColor.String(), "b", WordmarkText)
}

// StylesChanged notifies the skin changed.
func (h *Header) StylesChanged(s *config.Styles) {
	h.mx.Lock()
	h.styles = s
	h.mx.Unlock()
	h.SetBackgroundColor(s.BgColor())
}

// ClusterInfoUpdated notifies the cluster meta was updated.
func (h *Header) ClusterInfoUpdated(data *model.ClusterMeta) {
	h.setMeta(data)
}

// ClusterInfoChanged notifies the cluster meta was changed.
func (h *Header) ClusterInfoChanged(_, cur *model.ClusterMeta) {
	h.setMeta(cur)
}

func (h *Header) setMeta(m *model.ClusterMeta) {
	if m == nil {
		return
	}
	cp := *m
	acc := AccessUnknown
	if h.accessOf != nil {
		acc = h.accessOf(&cp)
	}
	h.mx.Lock()
	h.meta, h.access = &cp, acc
	k := h.noteReach(&cp)
	h.mx.Unlock()
	h.Pulse(k)
	if h.app != nil && h.app.IsRunning() {
		h.app.QueueUpdateDraw(func() {})
	}
}

// noteReach remembers how each cluster is reached, and tells the event of a
// change: one that was up and is gone is an error, one that was gone and is
// live again is good. A first connection is no event, and neither is a cluster
// that was never up. The caller holds mx.
func (h *Header) noteReach(m *model.ClusterMeta) Pulse {
	now := make(map[string]reachSeen)
	k := PulseNone
	see := func(name string, hl fleet.Health) {
		prev, known := h.reach[name]
		cur := prev
		switch {
		case hl == fleet.Offline && prev.live && !prev.down:
			cur.down = true
			if known {
				k = max(k, PulseError)
			}
		case hl == fleet.Live:
			cur.live = true
			if prev.down {
				cur.down = false
				k = max(k, PulseGood)
			}
		}
		now[name] = cur
	}
	if f := m.Fleet; f != nil {
		for i := range f.Members {
			see(f.Members[i].Name, f.Members[i].Health)
		}
	} else if m.Context != "" {
		see(m.Context, m.State)
	}
	h.reach = now

	return k
}

// Data is what the three lines tell now.
func (h *Header) Data() HeaderData {
	var d HeaderData
	if h.source != nil {
		d = h.source()
	}
	h.mx.RLock()
	defer h.mx.RUnlock()
	d.Meta = h.meta
	if d.Access == AccessUnknown {
		d.Access = h.access
	}
	if h.msg != "" {
		d.Message, d.MessageColor = h.msg, h.color
	}
	if h.wordmark != nil {
		d.Wordmark = h.wordmark()
	}

	return d
}

// Lines returns the three lines for width columns.
func (h *Header) Lines(width int) [HeaderLines]string {
	l, _ := h.lines(width)

	return l
}

func (h *Header) lines(width int) ([HeaderLines]string, HeaderData) {
	d := h.Data()
	h.mx.RLock()
	st := h.styles
	h.mx.RUnlock()

	ls := layoutHeader(st, &d, width)

	return ls, d
}

// Draw draws the three lines.
func (h *Header) Draw(screen tcell.Screen) {
	h.Box.Draw(screen)
	x, y, w, ht := h.GetInnerRect()
	if w <= 0 || ht <= 0 {
		return
	}
	lines, d := h.lines(w)
	// The name is in sight if the first line ends with it.
	h.markOn.Store(d.Wordmark != "" && strings.HasSuffix(lines[0], d.Wordmark))
	for i, l := range lines {
		if i >= ht {
			break
		}
		tview.Print(screen, l, x, y+i, w, tview.AlignLeft, tcell.ColorDefault)
	}
}

// statusColor reads the skin under the lock, as StylesChanged swaps it.
func (h *Header) statusColor(pick func(config.Status) config.Color) string {
	h.mx.RLock()
	defer h.mx.RUnlock()

	return pick(h.styles.Frame().Status).String()
}

// Err shows an error over the keys for a while.
func (h *Header) Err(msg string) {
	h.say(msg, h.statusColor(func(s config.Status) config.Color { return s.ErrorColor }))
}

// Warn shows a warning over the keys for a while.
func (h *Header) Warn(msg string) {
	h.say(msg, h.statusColor(func(s config.Status) config.Color { return s.PendingColor }))
}

// Info shows a note over the keys for a while.
func (h *Header) Info(msg string) {
	h.say(msg, h.statusColor(func(s config.Status) config.Color { return s.NewColor }))
}

// Reset takes the message away.
func (h *Header) Reset() {
	h.mx.Lock()
	defer h.mx.Unlock()
	h.clear()
}

func (h *Header) clear() {
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	h.msg = ""
}

func (h *Header) say(msg, color string) {
	h.mx.Lock()
	h.clear()
	h.msg, h.color = msg, color
	var ctx context.Context
	ctx, h.cancel = context.WithCancel(context.Background())
	h.mx.Unlock()

	if h.app == nil {
		return
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(headerMessageFor):
			h.app.QueueUpdateDraw(func() {
				if ctx.Err() == nil {
					h.Reset()
				}
			})
		}
	}()
}
