// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui/splash"
)

const (
	// SplashAnimation is how long the animated splash takes from its first draw.
	SplashAnimation = splash.WaterDuration + splash.RevealDuration

	// revisionFrom is when the revision shows, so it does not compete with the
	// drop.
	revisionFrom = 1300 * time.Millisecond
	// minSplashLevel is the brightness below which a cell is left blank.
	minSplashLevel = 0.02
)

// splashWater is the animation of the splash. Each part is timed from its first
// draw, so a slow start never skips the drop. Only the UI goroutine uses it.
type splashWater struct {
	now       func() time.Time
	start     time.Time
	revealing bool
	elapsed   time.Duration
}

// Animate has the splash play the water instead of standing still.
func (s *Splash) Animate() {
	s.water = &splashWater{now: time.Now}
}

// Settled tells if the water is gone and only the logo is left. What comes next
// can then be shown beneath the splash, and uncovered with Reveal.
func (s *Splash) Settled() bool {
	return s.water == nil || s.water.revealing || s.water.elapsed >= splash.WaterDuration
}

// Reveal starts the ring that uncovers the page drawn beneath the splash.
func (s *Splash) Reveal() {
	if s.water == nil || s.water.revealing {
		return
	}
	s.water.revealing, s.water.start, s.water.elapsed = true, time.Time{}, 0
}

// Revealed tells if nothing of the splash is left on screen.
func (s *Splash) Revealed() bool {
	return s.water == nil || s.water.revealing && s.water.elapsed >= splash.RevealDuration
}

func (w *splashWater) tick() time.Duration {
	now := w.now()
	if w.start.IsZero() {
		w.start = now
	}
	w.elapsed = now.Sub(w.start)

	return w.elapsed
}

func (s *Splash) drawWater(screen tcell.Screen) {
	x, y, w, h := s.GetRect()
	t := s.water.tick()
	l := layoutSplash(w, h)
	scene := splash.Scene{W: w, H: h, Art: l.art, Top: l.top}
	if s.water.revealing {
		s.drawReveal(screen, splash.Reveal(t, scene))

		return
	}

	p := newSplashPalette(s.styles)
	for dy, row := range splash.Water(t, scene) {
		for dx, c := range row {
			p.set(screen, x+dx, y+dy, c)
		}
	}
	if t >= revisionFrom {
		s.drawRevision(screen, l.rev)
	}
}

// drawReveal draws the still splash but for what the ring has passed, which is
// put back as the page beneath drew it.
func (s *Splash) drawReveal(screen tcell.Screen, ring splash.Ring) {
	type beneath struct {
		x, y  int
		r     rune
		comb  []rune
		style tcell.Style
	}
	x, y, w, h := s.GetRect()
	open := make([]beneath, 0, w*h)
	for dy := range h {
		for dx := range w {
			if _, ok := ring.At(dx, dy); ok {
				r, comb, style, _ := screen.GetContent(x+dx, y+dy)
				open = append(open, beneath{x: x + dx, y: y + dy, r: r, comb: comb, style: style})
			}
		}
	}

	s.drawStill(screen)
	for _, b := range open {
		screen.SetContent(b.x, b.y, b.r, b.comb, b.style)
	}
	p := newSplashPalette(s.styles)
	for dy := range h {
		for dx := range w {
			if c, _ := ring.At(dx, dy); c.Rune != 0 {
				p.set(screen, x+dx, y+dy, c)
			}
		}
	}
}

// splashPalette turns the brightness of a cell into colors of the skin.
type splashPalette struct {
	bg, fg, logo tcell.Color
}

func newSplashPalette(styles *config.Styles) splashPalette {
	p := splashPalette{bg: styles.BgColor(), fg: styles.FgColor(), logo: styles.Body().LogoColor.Color()}
	if r, _, _ := p.fg.RGB(); r < 0 {
		// The terminal's own foreground cannot be mixed: do without the glint.
		p.fg = p.logo
	}

	return p
}

func (p splashPalette) set(s tcell.Screen, x, y int, c splash.Cell) {
	st := tcell.StyleDefault.Background(p.bg)
	if c.Rune == 0 || c.Level <= minSplashLevel {
		s.SetContent(x, y, ' ', nil, st)

		return
	}
	fg := blend(p.bg, blend(p.logo, p.fg, c.Glint), c.Level)
	s.SetContent(x, y, c.Rune, nil, st.Foreground(fg).Bold(c.Level > 0.8))
}

// blend mixes two colors, from a at 0 to b at 1. A color the terminal picks, such
// as its own background, counts as black.
func blend(a, b tcell.Color, by float64) tcell.Color {
	by = min(max(by, 0), 1)
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	mix := func(p, q int32) int32 {
		p, q = max(p, 0), max(q, 0)

		return p + int32(float64(q-p)*by)
	}

	return tcell.NewRGBColor(mix(ar, br), mix(ag, bg), mix(ab, bb))
}
