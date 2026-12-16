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
	SplashAnimation = splash.WaterDuration
	// minSplashLevel is the brightness below which a cell is left blank.
	minSplashLevel = 0.02
)

// splashWater is the animation of the splash. It is timed from its first draw, so
// a slow start never skips the drop. Only the UI goroutine uses it.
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

// Ready tells if the screen is about to open in the wake of the drop. It waits for
// Reveal, which is called once there is a page beneath to uncover.
func (s *Splash) Ready() bool {
	return s.water == nil || s.water.elapsed >= splash.OpenFrom
}

// Reveal lets the screen open to the page drawn beneath the splash.
func (s *Splash) Reveal() {
	if s.water != nil {
		s.water.revealing = true
	}
}

// Revealed tells if nothing of the splash is left on screen.
func (s *Splash) Revealed() bool {
	return s.water == nil || s.water.elapsed >= splash.WaterDuration
}

func (w *splashWater) tick() time.Duration {
	now := w.now()
	if w.start.IsZero() {
		w.start = now
	}
	w.elapsed = now.Sub(w.start)
	if !w.revealing && w.elapsed > splash.OpenFrom {
		// Hold the clock too, so that the water does not jump ahead when let go.
		w.start, w.elapsed = now.Add(-splash.OpenFrom), splash.OpenFrom
	}

	return w.elapsed
}

// drawWater leaves open cells as the page beneath drew them.
func (s *Splash) drawWater(screen tcell.Screen) {
	x, y, w, h := s.GetRect()
	l := layoutSplash(w, h)
	frame := splash.Water(s.water.tick(), splash.Scene{W: w, H: h, Art: l.art, Top: l.top})
	p := newSplashPalette(s.styles)
	for dy, row := range frame {
		for dx, c := range row {
			if !c.Open {
				p.set(screen, x+dx, y+dy, c)
			}
		}
	}
	s.drawRevisionAround(screen, l.rev, frame)
}

// drawRevisionAround draws the revision but for the cells that are open or under a crest.
func (s *Splash) drawRevisionAround(screen tcell.Screen, row int, frame splash.Frame) {
	if row >= len(frame) {
		return
	}
	type kept struct {
		x     int
		r     rune
		comb  []rune
		style tcell.Style
	}
	x, y, _, _ := s.GetRect()
	var keep []kept
	for dx, c := range frame[row] {
		if c.Open || c.Glint > 0 {
			r, comb, style, _ := screen.GetContent(x+dx, y+row)
			keep = append(keep, kept{x: x + dx, r: r, comb: comb, style: style})
		}
	}
	s.drawRevision(screen, row)
	for _, b := range keep {
		screen.SetContent(b.x, y+row, b.r, b.comb, b.style)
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
	if r, _, _ := p.logo.RGB(); r < 0 {
		// Nor can a logo in the terminal's own color: dim is all there is.
		s.SetContent(x, y, c.Rune, nil, st.Foreground(p.logo).Dim(c.Level < 0.5).Bold(c.Level > 0.8))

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
