// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui/splash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// splashRig draws an animated splash over a page of '#' at chosen times.
type splashRig struct {
	*Splash

	screen tcell.SimulationScreen
	clock  time.Time
	w, h   int
}

func newSplashRig(t *testing.T, w, h int) *splashRig {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(w, h)
	r := splashRig{Splash: NewSplash(config.NewStyles(), "v1.2.3"), screen: screen, clock: time.Unix(1000, 0), w: w, h: h}
	r.SetRect(0, 0, w, h)
	r.Animate()
	r.water.now = func() time.Time { return r.clock }

	return &r
}

func (r *splashRig) drawAfter(d time.Duration) string {
	r.clock = r.clock.Add(d)
	for y := range r.h {
		for x := range r.w {
			r.screen.SetContent(x, y, '#', nil, tcell.StyleDefault)
		}
	}
	r.Draw(r.screen)
	var b strings.Builder
	for y := range r.h {
		for x := range r.w {
			c, _, _, _ := r.screen.GetContent(x, y)
			b.WriteRune(c)
		}
		b.WriteByte('\n')
	}

	return b.String()
}

func TestSplashWaterStartsAtFirstDraw(t *testing.T) {
	r := newSplashRig(t, 100, 30)
	r.clock = r.clock.Add(time.Hour)

	first := r.drawAfter(0)
	assert.False(t, r.Ready(), "time before the first draw is not played")
	assert.Contains(t, first, "Revision v1.2.3")
	assert.NotContains(t, first, "#", "the page beneath is hidden")
}

func TestSplashWaterWaitsForThePageBeneath(t *testing.T) {
	r := newSplashRig(t, 100, 30)
	r.drawAfter(0)
	held := r.drawAfter(time.Minute)
	assert.True(t, r.Ready())
	assert.False(t, r.Revealed())
	assert.NotContains(t, held, "#")

	r.Reveal()
	assert.Equal(t, held, r.drawAfter(0), "the water goes on from where it waited")
}

func TestSplashRevealUncoversThePageBeneath(t *testing.T) {
	const opening = splash.WaterDuration - splash.OpenFrom
	r := newSplashRig(t, 100, 30)
	r.drawAfter(0)
	r.drawAfter(splash.OpenFrom)
	r.Reveal()

	rows := strings.Split(r.drawAfter(opening/2), "\n")
	mid, rev := []rune(rows[13]), []rune(rows[layoutSplash(100, 30).rev])
	assert.Equal(t, '#', mid[50], "open in the middle")
	assert.NotEqual(t, '#', mid[0], "still covered at the edge")
	assert.Equal(t, '#', rev[50], "the revision goes with the splash")
	assert.False(t, r.Revealed())

	last := r.drawAfter(opening / 2)
	assert.Equal(t, strings.Repeat(strings.Repeat("#", 100)+"\n", 30), last)
	assert.True(t, r.Revealed())
}

func TestSplashWaterAnySize(t *testing.T) {
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {10, 2}, {250, 70}} {
		r := newSplashRig(t, sz[0], sz[1])
		for range 8 {
			r.drawAfter(splash.WaterDuration / 5)
		}
		r.Reveal()
		for range 4 {
			r.drawAfter((splash.WaterDuration - splash.OpenFrom) / 3)
		}
	}
}

func TestSplashPaletteWithTerminalColors(t *testing.T) {
	styles := config.NewStyles()
	styles.Bosun.Body.FgColor = config.DefaultColor
	p := newSplashPalette(styles)
	assert.Equal(t, p.logo, p.fg, "no glint toward a color that is not known")
}

func TestSplashPaletteKeepsTheTerminalsLogoColor(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	p := splashPalette{bg: tcell.ColorDefault, fg: tcell.ColorDefault, logo: tcell.ColorDefault}
	p.set(screen, 0, 0, splash.Cell{Rune: 'O', Level: 1})
	_, _, style, _ := screen.GetContent(0, 0)
	fg, _, _ := style.Decompose()
	assert.Equal(t, tcell.ColorDefault, fg, "black would not show on a black terminal")
}
