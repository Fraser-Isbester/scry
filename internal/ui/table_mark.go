// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import "github.com/derailed/tcell/v2"

// markGlyph is drawn at the left edge of a marked row.
const markGlyph = '▌'

// markShare is how much of the mark color tints the background of a marked row.
const markShare = 0.22

// fallbackBg stands in for a table background that has no color of its own,
// as in a transparent skin. Terminals that are worth it are dark.
var fallbackBg = tcell.NewRGBColor(20, 20, 20)

// markTint returns the background of a marked row: the table background with a
// share of the mark color in it, so that every skin has a tint that suits it.
// A mark with no color leaves the background alone.
func markTint(mark, bg tcell.Color) tcell.Color {
	mr, mg, mb := mark.RGB()
	if mr < 0 {
		return bg
	}
	br, bgr, bb := bg.RGB()
	if br < 0 {
		br, bgr, bb = fallbackBg.RGB()
	}
	mix := func(base, over int32) int32 {
		return base + int32(float64(over-base)*markShare)
	}

	return tcell.NewRGBColor(mix(br, mr), mix(bgr, mg), mix(bb, mb))
}

// drawMarks puts the mark glyph in the padding left of the marked rows on
// screen. It is drawn, not part of the cells: the columns do not move, and what
// is copied or exported from the cells never has it.
func (t *Table) drawMarks(screen tcell.Screen) {
	if t.marks.Len() == 0 {
		return
	}
	rx, _, _, _ := t.GetRect()
	x, y, _, h := t.GetInnerRect()
	if x-1 < rx {
		// No padding to draw in.
		return
	}
	mark := t.styles.Table().MarkColor.Color()
	off, _ := t.GetOffset()
	// The header is the first line, the fixed row: rows follow the offset.
	for line := 1; line < h; line++ {
		id, ok := t.rowIDAt(off + line)
		if !ok {
			return
		}
		if !t.IsMarked(id) {
			continue
		}
		_, _, st, _ := screen.GetContent(x, y+line)
		_, bg, _ := st.Decompose()
		fg := mark
		if fg == bg {
			// On a cursor bar of the mark's own color.
			fg = t.selFgColor
		}
		screen.SetContent(x-1, y+line, markGlyph, nil, tcell.StyleDefault.Foreground(fg).Background(bg))
	}
}
