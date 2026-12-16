// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package splash

import (
	"math"
	"time"
)

// RevealDuration is how long the ring takes to clear the screen.
const RevealDuration = 450 * time.Millisecond

// revealRing is the ring, from its outer edge in.
var revealRing = []Cell{
	{Rune: 'O', Level: 1, Glint: 0.9},
	{Rune: '=', Level: 0.8, Glint: 0.5},
	{Rune: '-', Level: 0.55, Glint: 0.2},
	{Rune: '.', Level: 0.35},
}

// Ring is the last ripple: one that uncovers what lies beneath the splash as it
// grows from where the drop landed.
type Ring struct {
	x, y, front float64
}

// Reveal returns the ring at t.
func Reveal(t time.Duration, s Scene) Ring {
	x, y := s.strike()
	far := math.Hypot(max(x, 0), max(y, float64(s.H-1)-y)*cellAspect)
	u := min(max(t.Seconds()/RevealDuration.Seconds(), 0), 1)
	// Slow to leave the logo, then away. It ends with the ring off the screen.
	return Ring{x: x, y: y, front: math.Pow(u, 1.5) * (far + float64(len(revealRing)) + 1)}
}

// At tells what is at a cell: the ring itself if its rune is set, else what lies
// beneath if open, else the splash still.
func (r Ring) At(x, y int) (c Cell, open bool) {
	d := r.front - math.Hypot(float64(x)-r.x, (float64(y)-r.y)*cellAspect)
	switch {
	case d <= 0:
		return Cell{}, false
	case d < float64(len(revealRing)):
		return revealRing[int(d)], false
	}

	return Cell{}, true
}
