// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package splash

import (
	"math"
	"time"
)

const (
	// OpenFrom is when the screen starts to open in the middle, in the wake of the
	// drop.
	OpenFrom = 800 * time.Millisecond
	// WaterDuration is how long the water plays, until all of the screen is open.
	WaterDuration = OpenFrom + 800*time.Millisecond
)

const (
	waterFall     = 0.25 // seconds at which the drop starts to fall
	waterImpact   = 0.6  // seconds until the drop lands
	waterLambda   = 5.5  // ring spacing in cells, about
	waterFollow   = 0.38 // height of the rings behind the first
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

// waterSmooth eases from 0 to 1 as v goes from 0 to end.
func waterSmooth(end, v float64) float64 {
	v = min(max(v/end, 0), 1)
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

// waterTrain is the rings of the one drop, all moving out at the same speed.
type waterTrain struct {
	// front is how far the first ring has come, and lag how far behind it the
	// screen opens.
	front, lag float64
	lambda     float64
	amp        float64
}

func newWaterTrain(tau, rmax float64) waterTrain {
	// The opening takes from OpenFrom to the end to reach the farthest corner.
	speed := rmax / (WaterDuration - OpenFrom).Seconds()
	w := waterTrain{front: speed * tau, lag: speed * (OpenFrom.Seconds() - waterImpact)}
	// A whole number of rings fits, so that the opening is edged by a crest.
	w.lambda = w.lag / max(math.Round(w.lag/waterLambda), 1)
	w.amp = (0.4 + 0.6*math.Exp(-w.front/(0.6*rmax))) * waterSmooth(0.06, tau)

	return w
}

// Water is the frame at t of a drop landing on a still surface of faint
// characters around the art. Its rings wash the art away as they spread, and the
// screen opens behind them to what lies beneath.
func Water(t time.Duration, sc Scene) Frame {
	w, h := sc.W, sc.H
	f := newFrame(w, h)
	if w <= 0 || h <= 0 {
		return f
	}
	s := min(max(t, 0), WaterDuration).Seconds()
	cx, cy := sc.strike()
	rmax := math.Hypot(cx, max(cy, float64(h-1)-cy)*cellAspect) + 1
	tau := s - waterImpact

	// The surface is dim at first and settles into view as the drop falls.
	tex := 0.09 + 0.07*waterSmooth(0.3, s)
	if tau >= 0 {
		tex += 0.05 * math.Exp(-tau*3)
	}
	train := newWaterTrain(max(tau, 0), rmax)

	for y := range f {
		dy := (float64(y) - cy) * cellAspect
		for x := range f[y] {
			c := Cell{}
			if v := waterHash(x, y, 1); v%100 < 14 {
				c = Cell{Rune: waterTexture[int(v>>8)%len(waterTexture)], Level: tex * (0.6 + 0.4*float64(v>>20&255)/255)}
			}
			if tau > 0 {
				c = train.wave(c, math.Hypot(float64(x)-cx, dy))
			}
			if c.Level <= minPondLevel {
				c = Cell{Open: c.Open}
			}
			f[y][x] = c
		}
	}

	waterArt(f, sc, train, s, cx, cy)
	waterDrop(f, s, cx, cy)
	if tau > 0 {
		waterSplash(f, tau, cx, cy)
	}
	return f
}

const minPondLevel = 0.02

// wave lays the rings at distance r over cell c: the first is tall, low ones
// follow, and behind those the cell is open.
func (w waterTrain) wave(c Cell, r float64) Cell {
	d := w.front - r
	var env float64
	switch {
	case d < -2.5:
		return c
	case d >= w.lag+0.5:
		return Cell{Open: true}
	case d < 0:
		env = w.amp * math.Exp(-(d*d)/1.5)
	default:
		env = max(w.amp*math.Exp(-d/(1.5*waterLambda)), waterFollow)
	}
	hgt := env * math.Cos(2*math.Pi*d/w.lambda)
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

// waterArt floats the art on the water until the front has passed. Tall crests
// roll over it.
func waterArt(f Frame, sc Scene, train waterTrain, s, cx, cy float64) {
	aw := 0
	for _, a := range sc.Art {
		aw = max(aw, len([]rune(a)))
	}
	x0, y0 := (sc.W-aw)/2, sc.Top
	up := waterSmooth(waterFall, s)
	for dy, a := range sc.Art {
		for dx, r := range []rune(a) {
			x, y := x0+dx, y0+dy
			if y < 0 || y >= len(f) || x < 0 || x >= len(f[y]) || f[y][x].Open {
				continue
			}
			behind := train.front - math.Hypot(float64(x)-cx, (float64(y)-cy)*cellAspect)
			level := up * (1 - waterSmooth(train.lag, behind))
			under := f[y][x]
			if r == ' ' {
				// Specks of water between the strokes would garble the letters.
				if under.Glint <= waterArtCover {
					f[y][x].Level *= 1 - level
				}
				continue
			}
			if level <= minPondLevel || under.Glint > waterArtCover || under.Level > level {
				continue
			}
			f[y][x] = Cell{Rune: r, Level: level}
		}
	}
}

// waterDrop draws the falling drop and its trail, accelerating into the impact.
func waterDrop(f Frame, s, cx, cy float64) {
	if s < waterFall || s >= waterImpact {
		return
	}
	p := (s - waterFall) / (waterImpact - waterFall)
	head := p * p * cy
	x := int(math.Round(cx))
	trail := []struct {
		r rune
		l float64
	}{{'|', 0.6}, {':', 0.42}, {'.', 0.26}, {'.', 0.14}}
	waterSet(f, x, int(math.Round(head)), Cell{Rune: 'O', Level: 1, Glint: 0.8})
	for i, tr := range trail {
		waterSet(f, x, int(math.Round(head))-1-i, Cell{Rune: tr.r, Level: tr.l, Glint: 0.3})
	}
}

// waterSplash is the burst at the impact: a flash and droplets thrown up in arcs.
func waterSplash(f Frame, tau, cx, cy float64) {
	if tau < 0.22 {
		k := 1 - tau/0.22
		rad := 2.6 * k
		for dy := -2; dy <= 2; dy++ {
			for dx := -5; dx <= 5; dx++ {
				d := math.Hypot(float64(dx), float64(dy)*cellAspect)
				if d <= rad {
					waterSet(f, int(math.Round(cx))+dx, int(math.Round(cy))+dy,
						Cell{Rune: '@', Level: 0.5 + 0.5*k, Glint: k})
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
			Cell{Rune: r, Level: 1 - tau/life, Glint: 0.6})
	}
}
