// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package splash

import (
	"math"
	"time"
)

// WaterDuration is how long the water plays, up to the logo alone.
const WaterDuration = 1800 * time.Millisecond

const (
	waterImpact   = 0.35 // seconds until the drop lands
	waterSpread   = 1.1  // seconds the front takes to reach the farthest corner
	waterCalmFrom = 1.2  // seconds at which the surface starts to settle
	waterLambda   = 5.5  // ring spacing in cells
	waterArtRise  = 26.0 // cells behind the front at which the art is fully up
	waterArtLate  = 1.0  // seconds at which the art rises wherever the front is
	waterArtDone  = 1.5  // seconds by which all of the art is fully up
	waterArtCover = 0.2  // glint above which a crest hides the art
)

// waterCrest is the glyph ladder from a low swell to a tall crest.
var waterCrest = []rune{'.', '-', '~', '=', 'o', 'O', '@'}

// waterTexture is the faint still surface.
var waterTexture = []rune{'.', ',', '-', '~', '\'', '`'}

func waterHash(x, y, salt int) uint32 {
	h := uint32(x)*0x9e3779b1 ^ uint32(y)*0x85ebca6b ^ uint32(salt)*0xc2b2ae35
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 12
	h *= 0x297a2d39
	h ^= h >> 15
	return h
}

func waterSmooth(a, b, v float64) float64 {
	if b == a {
		return 0
	}
	v = min(max((v-a)/(b-a), 0), 1)
	return v * v * (3 - 2*v)
}

// waterSet writes a cell if it is in bounds and brighter than what is there, so
// overlapping parts of the scene never dim each other.
func waterSet(f Frame, x, y int, c Cell) {
	if y < 0 || y >= len(f) || x < 0 || x >= len(f[y]) {
		return
	}
	if c.Level >= f[y][x].Level {
		f[y][x] = c
	}
}

// Water is the frame at t of a drop landing on a still surface of faint
// characters. Rings spread out to the edges, and the first uncovers the art as
// it passes. The water then fades away until only the art is left.
func Water(t time.Duration, sc Scene) Frame {
	w, h := sc.W, sc.H
	f := newFrame(w, h)
	if w <= 0 || h <= 0 {
		return f
	}
	s := min(max(t, 0), WaterDuration).Seconds()
	// fade eases the water out so the last frame holds nothing but the art.
	fade := 1 - waterSmooth(waterCalmFrom, WaterDuration.Seconds(), s)
	cx, cy := sc.strike()
	rmax := math.Hypot(cx, max(cy, float64(h-1)-cy)*cellAspect) + 1
	tau := s - waterImpact

	// The surface is dim at first and settles into view as the drop falls.
	tex := 0.09 + 0.07*waterSmooth(0, 0.3, s)
	if tau >= 0 {
		tex += 0.05 * math.Exp(-tau*3)
	}

	var front, amp float64
	if tau > 0 {
		// Past the last corner the front keeps its final speed so the rings leave
		// the screen instead of freezing against the edge while the scene fades.
		u := tau / waterSpread
		front = rmax * (1 - math.Pow(1-min(u, 1), 1.7))
		front += max(u-1, 0) * rmax * 1.7
		amp = (0.4 + 0.6*math.Exp(-front/(0.6*rmax))) * waterSmooth(0, 0.06, tau)
	}

	for y := range f {
		dy := (float64(y) - cy) * cellAspect
		for x := range f[y] {
			c := Cell{}
			if v := waterHash(x, y, 1); v%100 < 14 {
				c = Cell{Rune: waterTexture[int(v>>8)%len(waterTexture)], Level: tex * (0.6 + 0.4*float64(v>>20&255)/255)}
			}
			if tau > 0 {
				c = waterWave(c, math.Hypot(float64(x)-cx, dy), front, amp)
			}
			c.Level *= fade
			c.Glint *= fade
			if c.Level <= minPondLevel {
				c = Cell{}
			}
			f[y][x] = c
		}
	}

	if tau > 0 {
		waterArt(f, sc, s, front, cx, cy)
	}
	waterDrop(f, s, cx, cy, fade)
	if tau > 0 {
		waterSplash(f, tau, cx, cy, fade)
	}
	return f
}

const minPondLevel = 0.02

// waterWave lays the wave packet at distance r over cell c: sharp at the front,
// fading behind it so only a few rings follow.
func waterWave(c Cell, r, front, amp float64) Cell {
	d := front - r
	var env float64
	switch {
	case d < -2.5:
		return c
	case d < 0:
		env = math.Exp(-(d * d) / 1.5)
	default:
		env = math.Exp(-d / (1.5 * waterLambda))
	}
	hgt := amp * env * math.Cos(2*math.Pi*d/waterLambda)
	switch {
	case hgt > 0.2:
		i := min(int((hgt-0.2)/0.8*float64(len(waterCrest))), len(waterCrest)-1)
		return Cell{Rune: waterCrest[i], Level: max(c.Level, 0.2+0.8*hgt), Glint: hgt * hgt}
	case hgt < -0.55:
		// Troughs read as a dim hollow between the crests.
		return Cell{Rune: '.', Level: max(c.Level, 0.1-0.2*hgt)}
	}
	return c
}

// waterArt surfaces the art behind the front, from the middle out. Tall crests
// still roll over it. It does not fade with the water.
func waterArt(f Frame, sc Scene, s, front, cx, cy float64) {
	aw := 0
	for _, a := range sc.Art {
		aw = max(aw, len([]rune(a)))
	}
	x0, y0 := (sc.W-aw)/2, sc.Top
	// On a small screen the front has too little room to uncover the edges, so
	// the clock finishes what it started.
	late := waterSmooth(waterArtLate, waterArtDone, s)
	for dy, a := range sc.Art {
		for dx, r := range []rune(a) {
			x, y := x0+dx, y0+dy
			if y < 0 || y >= len(f) || x < 0 || x >= len(f[y]) {
				continue
			}
			behind := front - math.Hypot(float64(x)-cx, (float64(y)-cy)*cellAspect)
			level := max(waterSmooth(2, waterArtRise, behind), late)
			under := f[y][x]
			if r == ' ' {
				// Specks of water between the strokes would garble the letters.
				if under.Glint == 0 {
					f[y][x].Level *= 1 - level
				}
				continue
			}
			if level <= minPondLevel || under.Glint > waterArtCover && under.Level > level {
				continue
			}
			// Fresh out of the water the letters glint, then take the logo color.
			f[y][x] = Cell{Rune: r, Level: level, Glint: 0.8 * (1 - level)}
		}
	}
}

// waterDrop draws the falling drop and its trail, accelerating into the impact.
func waterDrop(f Frame, s, cx, cy, fade float64) {
	if s >= waterImpact {
		return
	}
	p := s / waterImpact
	head := p * p * cy
	x := int(math.Round(cx))
	trail := []struct {
		r rune
		l float64
	}{{'|', 0.6}, {':', 0.42}, {'.', 0.26}, {'.', 0.14}}
	waterSet(f, x, int(math.Round(head)), Cell{Rune: 'O', Level: fade, Glint: 0.8})
	for i, tr := range trail {
		waterSet(f, x, int(math.Round(head))-1-i, Cell{Rune: tr.r, Level: tr.l * fade, Glint: 0.3})
	}
}

// waterSplash is the burst at the impact: a flash and droplets thrown up in arcs.
func waterSplash(f Frame, tau, cx, cy, fade float64) {
	if tau < 0.22 {
		k := 1 - tau/0.22
		rad := 2.6 * k
		for dy := -2; dy <= 2; dy++ {
			for dx := -5; dx <= 5; dx++ {
				d := math.Hypot(float64(dx), float64(dy)*cellAspect)
				if d <= rad {
					waterSet(f, int(math.Round(cx))+dx, int(math.Round(cy))+dy,
						Cell{Rune: '@', Level: (0.5 + 0.5*k) * fade, Glint: k})
				}
			}
		}
	}
	const g = 140.0
	for i := range 8 {
		vx := (float64(i) - 3.5) * 8
		vy := 30 + float64(waterHash(i, 7, 3)%1000)/1000*18
		life := 2 * vy / g
		if tau >= life {
			continue
		}
		x := cx + vx*tau
		y := cy - vy*tau + 0.5*g*tau*tau
		r := 'o'
		if tau > life*0.6 {
			r = '.'
		}
		waterSet(f, int(math.Round(x)), int(math.Round(y)),
			Cell{Rune: r, Level: (1 - tau/life) * fade, Glint: 0.6})
	}
}
