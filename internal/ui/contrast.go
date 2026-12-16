// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"math"

	"github.com/derailed/tcell/v2"
)

// minContrast is the contrast under which text is hard to read (WCAG AA).
const minContrast = 4.5

// readableOn returns the color to write in on a bar of color bg: want if it can
// be read there, else whichever of want and other reads better. The cursor bar
// takes the color of its row, which no single text color suits.
func readableOn(bg, want, other tcell.Color) tcell.Color {
	w, ok := contrast(bg, want)
	if !ok || w >= minContrast {
		return want
	}
	if o, ok := contrast(bg, other); ok && o > w {
		return other
	}

	return want
}

// contrast is the WCAG contrast ratio of two colors, 1 to 21. It is not known
// for the colors a terminal picks.
func contrast(a, b tcell.Color) (float64, bool) {
	la, oka := luminance(a)
	lb, okb := luminance(b)
	if !oka || !okb {
		return 0, false
	}

	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05), true
}

func luminance(c tcell.Color) (float64, bool) {
	r, g, b := c.RGB()
	if r < 0 {
		return 0, false
	}
	lin := func(v int32) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}

		return math.Pow((f+0.055)/1.055, 2.4)
	}

	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b), true
}
