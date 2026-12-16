// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package splash

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func waterFrame(t time.Duration, w, h int, art []string) Frame {
	return Water(t, Scene{W: w, H: h, Art: art, Top: (h - len(art)) / 2})
}

func TestWaterSizes(t *testing.T) {
	for _, sz := range [][2]int{{0, 0}, {0, 5}, {5, 0}, {1, 1}, {15, 10}, {100, 30}} {
		for _, at := range []time.Duration{-time.Second, 0, 200 * time.Millisecond, time.Second, WaterDuration, time.Hour} {
			f := waterFrame(at, sz[0], sz[1], nil)
			if len(f) != sz[1] {
				t.Fatalf("%v at %v: %d rows", sz, at, len(f))
			}
			for _, row := range f {
				if len(row) != sz[0] {
					t.Fatalf("%v at %v: row of %d", sz, at, len(row))
				}
			}
		}
	}
}

func TestWaterPure(t *testing.T) {
	a := waterFrame(700*time.Millisecond, 60, 20, nil)
	waterFrame(1200*time.Millisecond, 60, 20, nil)
	if b := waterFrame(700*time.Millisecond, 60, 20, nil); !reflect.DeepEqual(a, b) {
		t.Fatal("frame depends on more than t and size")
	}
}

// waterFarthestLit is the distance, in round cells, of the farthest bright
// crest from the center.
func waterFarthestLit(f Frame) float64 {
	h, w := len(f), len(f[0])
	cx, cy := float64(w-1)/2, float64(h-1)/2
	var far float64
	for y := range f {
		for x, c := range f[y] {
			if c.Glint > 0.3 {
				far = max(far, math.Hypot(float64(x)-cx, (float64(y)-cy)*cellAspect))
			}
		}
	}
	return far
}

func TestWaterFrontGrows(t *testing.T) {
	prev := 0.0
	for _, ms := range []int{700, 800, 900, 1000, 1100} {
		r := waterFarthestLit(waterFrame(time.Duration(ms)*time.Millisecond, 120, 40, nil))
		if r <= prev {
			t.Fatalf("front at %dms is %.1f, not past %.1f", ms, r, prev)
		}
		prev = r
	}
}

func TestWaterDropFalls(t *testing.T) {
	row := func(at time.Duration) int {
		for y, r := range waterFrame(at, 41, 21, nil) {
			if r[20].Rune == 'O' && r[20].Level > 0.9 {
				return y
			}
		}
		return -1
	}
	if a, b := row(400*time.Millisecond), row(550*time.Millisecond); a < 0 || b <= a {
		t.Fatalf("drop rows %d then %d", a, b)
	}
}

func waterOpen(f Frame) (n int) {
	for _, c := range waterFlat(f) {
		if c.Open {
			n++
		}
	}
	return n
}

func TestWaterOpensUntilNothingIsLeft(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {250, 70}, {15, 10}, {1, 1}} {
		if n := waterOpen(waterFrame(OpenFrom, sz[0], sz[1], waterTestArt)); n != 0 {
			t.Fatalf("%v: %d cells open too early", sz, n)
		}
		prev := 0
		for i := 1; i <= 8; i++ {
			at := OpenFrom + (WaterDuration-OpenFrom)*time.Duration(i)/8
			n := waterOpen(waterFrame(at, sz[0], sz[1], waterTestArt))
			if n < prev {
				t.Fatalf("%v: %d open cells after %d", sz, n, prev)
			}
			prev = n
		}
		for _, c := range waterFlat(waterFrame(WaterDuration, sz[0], sz[1], waterTestArt)) {
			if c != (Cell{Open: true}) {
				t.Fatalf("%v: final frame holds %+v", sz, c)
			}
		}
	}
}

var waterTestArt = []string{"####################", "## ## ## ## ## ## ##"}

// waterArtCells counts the art's glyph, which the water never uses.
func waterArtCells(f Frame) (n int) {
	for _, c := range waterFlat(f) {
		if c.Rune == '#' {
			n++
		}
	}
	return n
}

func TestWaterWashesTheArtAway(t *testing.T) {
	const glyphs = 34 // of waterTestArt
	for _, sz := range [][2]int{{100, 30}, {24, 10}, {250, 70}} {
		if n := waterArtCells(waterFrame(waterFall*1000*time.Millisecond, sz[0], sz[1], waterTestArt)); n != glyphs {
			t.Fatalf("%v: %d art cells before the drop, want %d", sz, n, glyphs)
		}
	}
	// Letters bob between the crests on the way, so only the end is exact.
	if n := waterArtCells(waterFrame(time.Second, 100, 30, waterTestArt)); n != 0 {
		t.Fatalf("%d art cells left", n)
	}
	// Art wider than the screen is cropped, not a panic.
	waterFrame(time.Second, 5, 1, waterTestArt)
}

func waterFlat(f Frame) []Cell {
	var out []Cell
	for _, r := range f {
		out = append(out, r...)
	}
	return out
}

func TestWaterTextureFromStart(t *testing.T) {
	var n int
	for _, c := range waterFlat(waterFrame(0, 100, 30, nil)) {
		if c.Rune != 0 && c.Level > 0.02 {
			n++
			if c.Rune != 'O' && c.Level > 0.3 {
				t.Fatalf("texture too bright: %+v", c)
			}
		}
	}
	if n < 100 || n > 1000 {
		t.Fatalf("texture has %d cells", n)
	}
}

func BenchmarkWaterLarge(b *testing.B) {
	for range b.N {
		waterFrame(700*time.Millisecond, 250, 70, nil)
	}
}
