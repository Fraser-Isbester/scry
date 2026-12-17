// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui_test

import (
	"strings"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogoBigArt(t *testing.T) {
	assert.Equal(t, []string{
		"██████╗  ██████╗ ███████╗██╗   ██╗███╗   ██╗",
		"██╔══██╗██╔═══██╗██╔════╝██║   ██║████╗  ██║",
		"██████╔╝██║   ██║███████╗██║   ██║██╔██╗ ██║",
		"██╔══██╗██║   ██║╚════██║██║   ██║██║╚██╗██║",
		"██████╔╝╚██████╔╝███████║╚██████╔╝██║ ╚████║",
		"╚═════╝  ╚═════╝ ╚══════╝ ╚═════╝ ╚═╝  ╚═══╝",
	}, ui.LogoBig)
}

func drawSplash(t *testing.T, w, h int) []string {
	t.Helper()
	s := ui.NewSplash(config.NewStyles(), "v1.2.3")
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	t.Cleanup(screen.Fini)
	screen.SetSize(w, h)
	s.SetRect(0, 0, w, h)
	s.Draw(screen)

	rows := make([]string, h)
	for y := range h {
		var sb strings.Builder
		for x := range w {
			r, _, _, _ := screen.GetContent(x, y)
			sb.WriteRune(r)
		}
		rows[y] = sb.String()
	}

	return rows
}

// find returns the row and column where text starts, or -1.
func find(rows []string, text string) (row, col int) {
	for y, r := range rows {
		if i := strings.Index(r, text); i >= 0 {
			return y, len([]rune(r[:i]))
		}
	}

	return -1, -1
}

func TestSplashBigCentred(t *testing.T) {
	const w, h = 100, 30
	rows := drawSplash(t, w, h)

	y, x := find(rows, ui.LogoBig[0])
	require.NotEqual(t, -1, y, "big art not drawn")
	artW := len([]rune(ui.LogoBig[0]))
	assert.Equal(t, (w-artW)/2, x)

	ry, rx := find(rows, "v1.2.3")
	require.NotEqual(t, -1, ry, "revision not drawn")
	// Art, one blank row, then the revision: the block is centered.
	block := len(ui.LogoBig) + 2
	assert.Equal(t, y+len(ui.LogoBig)+1, ry)
	assert.Equal(t, (h-block)/2, y)
	assert.InDelta(t, (w-len("Revision v1.2.3"))/2, rx-len("Revision "), 1)
}

func TestSplashFallsBackToSmall(t *testing.T) {
	// Too narrow for the big art, wide enough for the small.
	rows := drawSplash(t, 40, 20)
	by, _ := find(rows, ui.LogoBig[0])
	assert.Equal(t, -1, by)
	sy, _ := find(rows, strings.TrimSpace(ui.LogoSmall[2]))
	assert.NotEqual(t, -1, sy, "small art not drawn")
	ry, _ := find(rows, "v1.2.3")
	assert.NotEqual(t, -1, ry)

	// Too short for the big art.
	rows = drawSplash(t, 100, 7)
	by, _ = find(rows, ui.LogoBig[0])
	assert.Equal(t, -1, by)
	ry, _ = find(rows, "v1.2.3")
	assert.NotEqual(t, -1, ry)
}

func TestSplashTinyScreenDoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() { drawSplash(t, 10, 2) })
	assert.NotPanics(t, func() { drawSplash(t, 1, 1) })
}
