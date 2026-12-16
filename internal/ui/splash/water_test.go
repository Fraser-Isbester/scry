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
	for _, ms := range []int{450, 550, 700, 850, 1000} {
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
	if a, b := row(150*time.Millisecond), row(300*time.Millisecond); a < 0 || b <= a {
		t.Fatalf("drop rows %d then %d", a, b)
	}
}

func TestWaterWithoutArtEndsBlank(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {15, 10}} {
		for _, c := range waterFlat(waterFrame(WaterDuration, sz[0], sz[1], nil)) {
			if c.Rune != 0 || c.Level != 0 {
				t.Fatalf("%v: final frame is not blank: %+v", sz, c)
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

func TestWaterArtSurfacesAfterImpact(t *testing.T) {
	for _, at := range []time.Duration{0, 200 * time.Millisecond, 350 * time.Millisecond} {
		if n := waterArtCells(waterFrame(at, 100, 30, waterTestArt)); n != 0 {
			t.Fatalf("%d art cells at %v, before the drop landed", n, at)
		}
	}
	if n := waterArtCells(waterFrame(800*time.Millisecond, 100, 30, waterTestArt)); n == 0 {
		t.Fatal("no art behind the front")
	}
}

func TestWaterEndsOnArt(t *testing.T) {
	want := 34 // the glyphs of waterTestArt
	for _, sz := range [][2]int{{100, 30}, {24, 10}, {250, 70}} {
		f := waterFrame(WaterDuration, sz[0], sz[1], waterTestArt)
		n := 0
		for _, c := range waterFlat(f) {
			if c.Rune == 0 {
				continue
			}
			n++
			if c.Rune != '#' || c.Level != 1 || c.Glint != 0 {
				t.Fatalf("%v: final frame holds %+v", sz, c)
			}
		}
		if n != want {
			t.Fatalf("%v: %d cells, want %d", sz, n, want)
		}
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
