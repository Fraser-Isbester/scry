// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package splash computes the frames of the startup animation. They are pure
// functions of elapsed time and size, so a late or dropped redraw never changes
// what is shown at a given moment.
package splash

// cellAspect is how much taller than wide a terminal cell is. Vertical distances
// are multiplied by it so that rings look round.
const cellAspect = 2.0

// Cell is one terminal cell of a frame.
type Cell struct {
	// Rune is what to draw; zero means blank.
	Rune rune
	// Level is the brightness, from 0 (the background) to 1 (the logo color).
	Level float64
	// Glint, from 0 to 1, pulls the color on toward the foreground color: foam and
	// wave crests.
	Glint float64
	// Open is set once the rings have passed: the splash is gone from here and
	// what lies beneath shows.
	Open bool
}

// Frame is a grid of cells, addressed as Frame[y][x].
type Frame [][]Cell

func newFrame(w, h int) Frame {
	w, h = max(w, 0), max(h, 0)
	f := make(Frame, h)
	for y := range f {
		f[y] = make([]Cell, w)
	}

	return f
}

// Scene is the screen the animation plays on. Any size will do, zero included.
type Scene struct {
	W, H int
	// Art is the logo, centered across with its first row at Top. It may be
	// empty.
	Art []string
	Top int
}

// strike is where the drop lands: the middle of the art, or of the screen
// without one.
func (s Scene) strike() (x, y float64) {
	x, y = float64(s.W-1)/2, float64(s.H-1)/2
	if len(s.Art) > 0 {
		y = float64(s.Top) + float64(len(s.Art)-1)/2
	}

	return x, y
}
