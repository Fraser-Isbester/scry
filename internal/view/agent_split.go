// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

// agentPreset is how much of the screen the panel asks for.
type agentPreset int

const (
	presetNarrow agentPreset = iota
	presetWide
	presetFull
	numPresets

	narrowMinCols  = 44
	narrowPercent  = 35
	wideMinCols    = 60
	widePercent    = 50
	minContentCols = 60
)

func (p agentPreset) String() string {
	switch p {
	case presetNarrow:
		return "narrow"
	case presetWide:
		return "wide"
	default:
		return "full"
	}
}

// panelCols returns how many columns of total the panel takes, and whether it
// takes them all because what is left for the view would be too narrow.
func panelCols(total int, p agentPreset) (cols int, takeover bool) {
	switch p {
	case presetNarrow:
		cols = max(narrowMinCols, total*narrowPercent/100)
	case presetWide:
		cols = max(wideMinCols, total*widePercent/100)
	case presetFull:
		return total, true
	}
	if total-cols < minContentCols {
		return total, true
	}

	return cols, false
}

// agentSplit lays the views and the agent panel side by side. The views are
// resized, never covered. When the panel is hidden, the views take everything.
type agentSplit struct {
	*tview.Box

	content    tview.Primitive
	panel      tview.Primitive
	shown      bool
	preset     agentPreset
	panelFocus bool
	// moved is called when a click hands the focus from one side to the other.
	moved func(toPanel bool)
	// focusColor is read on every draw, so a skin change shows at once.
	focusColor func() tcell.Color
}

func newAgentSplit(content, panel tview.Primitive) *agentSplit {
	return &agentSplit{Box: tview.NewBox(), content: content, panel: panel}
}

// takeover tells whether the panel covers the views right now.
func (s *agentSplit) takeover() bool {
	if !s.shown || s.panel == nil {
		return false
	}
	_, _, w, _ := s.GetRect()
	_, t := panelCols(w, s.preset)

	return t
}

// Width returns the columns the panel has, 0 when it is hidden.
func (s *agentSplit) Width() int {
	if !s.shown {
		return 0
	}
	_, _, w, _ := s.GetRect()
	c, _ := panelCols(w, s.preset)

	return c
}

// Draw sizes the two sides from the room there is, then draws them.
func (s *agentSplit) Draw(screen tcell.Screen) {
	x, y, w, h := s.GetRect()
	switch {
	case !s.shown || s.panel == nil:
		s.content.SetRect(x, y, w, h)
		s.content.Draw(screen)
	case s.takeover():
		s.panel.SetRect(x, y, w, h)
		s.panel.Draw(screen)
	default:
		pw, _ := panelCols(w, s.preset)
		s.content.SetRect(x, y, w-pw, h)
		s.content.Draw(screen)
		s.panel.SetRect(x+w-pw, y, pw, h)
		s.panel.Draw(screen)
		switch {
		case s.panel.HasFocus():
			s.markFocused(screen, x+w-pw, y, pw, h)
		case s.content.HasFocus():
			s.markFocused(screen, x, y, w-pw, h)
		}
	}
}

// doubled maps the light box runes the TUI library draws to double-line ones.
// The library defines focused borders but never draws them.
var doubled = map[rune]rune{
	'─': '═', '│': '║', '┌': '╔', '┐': '╗', '└': '╚', '┘': '╝',
	'├': '╠', '┤': '╣', '┬': '╦', '┴': '╩', '┼': '╬',
}

// markFocused restyles the outer edge of the side that has the keyboard.
// Only the light line runes of a bordered box change, so titles and a view
// without a border are left alone, whatever line runes its content draws.
func (s *agentSplit) markFocused(screen tcell.Screen, x, y, w, h int) {
	if w < 2 || h < 2 {
		return
	}
	// A border is a box with its four corners. Content that merely draws a
	// line rune at an edge, a table or a code block, is not one.
	for _, c := range [...]struct {
		x, y int
		r    rune
	}{{x, y, '┌'}, {x + w - 1, y, '┐'}, {x, y + h - 1, '└'}, {x + w - 1, y + h - 1, '┘'}} {
		if r, _, _, _ := screen.GetContent(c.x, c.y); r != c.r {
			return
		}
	}
	restyle := func(cx, cy int) {
		r, comb, st, _ := screen.GetContent(cx, cy)
		d, ok := doubled[r]
		if !ok {
			return
		}
		if s.focusColor != nil {
			st = st.Foreground(s.focusColor())
		}
		screen.SetContent(cx, cy, d, comb, st)
	}
	for i := range w {
		restyle(x+i, y)
		restyle(x+i, y+h-1)
	}
	for j := 1; j < h-1; j++ {
		restyle(x, y+j)
		restyle(x+w-1, y+j)
	}
}

// Focus gives the focus to the side that had it last.
func (s *agentSplit) Focus(delegate func(p tview.Primitive)) {
	if s.shown && s.panel != nil && (s.panelFocus || s.takeover()) {
		delegate(s.panel)

		return
	}
	delegate(s.content)
}

// HasFocus tells whether either side has the focus.
func (s *agentSplit) HasFocus() bool {
	return s.content.HasFocus() || (s.panel != nil && s.panel.HasFocus())
}

// InputHandler passes keys to the side that has the focus.
func (s *agentSplit) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return s.WrapInputHandler(func(evt *tcell.EventKey, setFocus func(tview.Primitive)) {
		for _, p := range []tview.Primitive{s.panel, s.content} {
			if p != nil && p.HasFocus() {
				if h := p.InputHandler(); h != nil {
					h(evt, setFocus)
				}

				return
			}
		}
	})
}

// MouseHandler passes the mouse to the side under it.
func (s *agentSplit) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return s.WrapMouseHandler(func(action tview.MouseAction, evt *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		if !s.InRect(evt.Position()) {
			return false, nil
		}
		sides := []tview.Primitive{s.content}
		if s.shown && s.panel != nil {
			sides = []tview.Primitive{s.panel, s.content}
			if s.takeover() {
				sides = sides[:1]
			}
		}
		for _, p := range sides {
			if consumed, capture := p.MouseHandler()(action, evt, setFocus); consumed {
				if action == tview.MouseLeftClick && s.shown {
					toPanel := p == s.panel
					changed := s.panelFocus != toPanel
					s.panelFocus = toPanel
					if changed && s.moved != nil {
						s.moved(toPanel)
					}
				}

				return true, capture
			}
		}

		return false, nil
	})
}
