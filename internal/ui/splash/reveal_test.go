// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package splash

import (
	"testing"
	"time"
)

func revealOpen(t time.Duration, s Scene) (open, ring int) {
	r := Reveal(t, s)
	for y := range s.H {
		for x := range s.W {
			c, ok := r.At(x, y)
			if ok {
				open++
			}
			if c.Rune != 0 {
				ring++
			}
		}
	}

	return open, ring
}

func TestRevealGrowsUntilAllIsOpen(t *testing.T) {
	for _, s := range []Scene{
		{W: 100, H: 30, Art: []string{"art"}, Top: 13},
		{W: 250, H: 70},
		{W: 15, H: 10, Art: []string{"art"}, Top: 0},
		{W: 1, H: 1},
	} {
		if open, ring := revealOpen(0, s); open != 0 || ring != 0 {
			t.Fatalf("%v: %d open and %d ring cells before the start", s, open, ring)
		}
		prev := 0
		for i := 1; i <= 9; i++ {
			open, _ := revealOpen(RevealDuration*time.Duration(i)/9, s)
			if open < prev {
				t.Fatalf("%v: %d open cells after %d", s, open, prev)
			}
			prev = open
		}
		if prev != s.W*s.H {
			t.Fatalf("%v: ends with %d of %d cells open", s, prev, s.W*s.H)
		}
	}
}
