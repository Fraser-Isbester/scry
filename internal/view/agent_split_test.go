// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"strings"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stripe is a view that fills its rect with one letter.
type stripe struct {
	*tview.Box
	ch      rune
	focused bool
	keys    []tcell.Key
}

func newStripe(ch rune) *stripe { return &stripe{Box: tview.NewBox(), ch: ch} }

func (s *stripe) Draw(screen tcell.Screen) {
	x, y, w, h := s.GetRect()
	for j := range h {
		for i := range w {
			screen.SetContent(x+i, y+j, s.ch, nil, tcell.StyleDefault)
		}
	}
}

func (s *stripe) Focus(func(tview.Primitive)) { s.focused = true }
func (s *stripe) Blur()                       { s.focused = false }
func (s *stripe) HasFocus() bool              { return s.focused }
func (s *stripe) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return func(e *tcell.EventKey, _ func(tview.Primitive)) { s.keys = append(s.keys, e.Key()) }
}

func TestPanelCols(t *testing.T) {
	uu := map[string]struct {
		total    int
		preset   agentPreset
		cols     int
		takeover bool
	}{
		"200 narrow": {200, presetNarrow, 70, false},
		"160 narrow": {160, presetNarrow, 56, false},
		"120 narrow": {120, presetNarrow, 44, false},
		"104 narrow": {104, presetNarrow, 44, false},
		"103 narrow": {103, presetNarrow, 103, true},
		"80 narrow":  {80, presetNarrow, 80, true},
		"200 wide":   {200, presetWide, 100, false},
		"160 wide":   {160, presetWide, 80, false},
		"120 wide":   {120, presetWide, 60, false},
		"119 wide":   {119, presetWide, 119, true},
		"80 wide":    {80, presetWide, 80, true},
		"200 full":   {200, presetFull, 200, true},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			cols, take := panelCols(u.total, u.preset)
			assert.Equal(t, u.cols, cols)
			assert.Equal(t, u.takeover, take)
		})
	}
}

func splitRows(t *testing.T, s *agentSplit, w, h int) []string {
	t.Helper()

	return drawLines(t, s, w, h)
}

func TestSplitWithoutPanelIsTheContent(t *testing.T) {
	c := newStripe('c')
	s := newAgentSplit(c, nil)
	s.shown = true
	rows := splitRows(t, s, 20, 3)
	assert.Equal(t, strings.Repeat("c", 20), rows[0])
	assert.False(t, s.takeover())
	s.Focus(func(p tview.Primitive) { assert.Same(t, c, p) })
}

func TestSplitHiddenGivesAllToContent(t *testing.T) {
	c, p := newStripe('c'), newStripe('p')
	s := newAgentSplit(c, p)
	rows := splitRows(t, s, 120, 4)
	assert.Equal(t, strings.Repeat("c", 120), rows[0])
	assert.Zero(t, s.Width())
}

func TestSplitDividesTheRoom(t *testing.T) {
	uu := map[string]struct {
		w, h       int
		panel, all int
	}{
		"200x50": {200, 50, 70, 200},
		"160x45": {160, 45, 56, 160},
		"120x35": {120, 35, 44, 120},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			c, p := newStripe('c'), newStripe('p')
			s := newAgentSplit(c, p)
			s.shown = true
			rows := splitRows(t, s, u.w, u.h)
			want := strings.Repeat("c", u.all-u.panel) + strings.Repeat("p", u.panel)
			assert.Equal(t, want, rows[0])
			assert.Equal(t, want, rows[u.h-1])
			assert.Equal(t, u.panel, s.Width())
			assert.False(t, s.takeover())
		})
	}
}

func TestSplitTakesOverSmallScreens(t *testing.T) {
	c, p := newStripe('c'), newStripe('p')
	s := newAgentSplit(c, p)
	s.shown = true
	rows := splitRows(t, s, 80, 24)
	assert.Equal(t, strings.Repeat("p", 80), rows[0])
	assert.True(t, s.takeover())
	assert.Equal(t, 80, s.Width())
}

func TestSplitFullPreset(t *testing.T) {
	c, p := newStripe('c'), newStripe('p')
	s := newAgentSplit(c, p)
	s.shown, s.preset = true, presetFull
	rows := splitRows(t, s, 200, 10)
	assert.Equal(t, strings.Repeat("p", 200), rows[0])
}

func TestSplitFocusFollowsTheLastSide(t *testing.T) {
	c, p := newStripe('c'), newStripe('p')
	s := newAgentSplit(c, p)
	s.SetRect(0, 0, 160, 40)

	var got tview.Primitive
	set := func(x tview.Primitive) { got = x }

	s.Focus(set)
	assert.Same(t, c, got, "hidden panel never takes the focus")

	s.shown = true
	s.Focus(set)
	assert.Same(t, c, got, "panel shown but not focused: content keeps it")

	s.panelFocus = true
	s.Focus(set)
	assert.Same(t, p, got)

	s.panelFocus = false
	s.SetRect(0, 0, 80, 24)
	s.Focus(set)
	assert.Same(t, p, got, "in takeover the panel has to take it")
}

func TestSplitKeysGoToTheFocusedSide(t *testing.T) {
	c, p := newStripe('c'), newStripe('p')
	s := newAgentSplit(c, p)
	s.shown = true
	c.focused = true
	h := s.InputHandler()
	h(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone), func(tview.Primitive) {})
	assert.Equal(t, []tcell.Key{tcell.KeyUp}, c.keys)
	assert.Empty(t, p.keys)

	c.focused, p.focused = false, true
	h(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), func(tview.Primitive) {})
	assert.Equal(t, []tcell.Key{tcell.KeyDown}, p.keys)
	assert.True(t, s.HasFocus())
}

func TestSplitIsDrawnOnASimulationScreen(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, scr.Init())
	defer scr.Fini()
	scr.SetSize(120, 35)

	e := newPanelEnv(t)
	c := newStripe('c')
	s := newAgentSplit(c, e.p)
	s.shown = true
	s.SetRect(0, 0, 120, 35)
	s.Draw(scr)
	scr.Show()

	cells, w, _ := scr.GetContents()
	assert.Equal(t, 'c', cells[0].Runes[0])
	assert.Equal(t, 'c', cells[75].Runes[0])
	assert.Equal(t, '┌', cells[76].Runes[0])
	assert.Equal(t, '┐', cells[w-1].Runes[0])
}

// bordered is a view with a light border and a title, like the real ones.
type bordered struct {
	*tview.Box
	focused bool
}

func newBordered(title string) *bordered {
	b := &bordered{Box: tview.NewBox()}
	b.SetBorder(true).SetTitle(title)

	return b
}

func (b *bordered) Focus(func(tview.Primitive)) { b.focused = true }
func (b *bordered) Blur()                       { b.focused = false }
func (b *bordered) HasFocus() bool              { return b.focused }

// MouseHandler hands itself, not its Box, to setFocus, as the real views do.
func (b *bordered) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return b.WrapMouseHandler(func(a tview.MouseAction, e *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		if a == tview.MouseLeftClick && b.InRect(e.Position()) {
			setFocus(b)

			return true, nil
		}

		return false, nil
	})
}

var focusRed = tcell.NewRGBColor(1, 2, 3)

type focusEnv struct {
	scr  tcell.SimulationScreen
	s    *agentSplit
	c, p *bordered
}

func newFocusEnv(t *testing.T) *focusEnv {
	t.Helper()
	scr := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, scr.Init())
	t.Cleanup(scr.Fini)
	scr.SetSize(120, 10)
	e := &focusEnv{scr: scr, c: newBordered("content"), p: newBordered("agent")}
	e.s = newAgentSplit(e.c, e.p)
	e.s.shown = true
	e.s.focusColor = func() tcell.Color { return focusRed }
	e.s.SetRect(0, 0, 120, 10)

	return e
}

func (e *focusEnv) cell(x, y int) (rune, tcell.Color) {
	r, _, st, _ := e.scr.GetContent(x, y)
	fg, _, _ := st.Decompose()

	return r, fg
}

func (e *focusEnv) draw() { e.s.Draw(e.scr); e.scr.Show() }

// contentLeft is the first column of the panel: 120 columns, 44 for the panel.
const panelLeft = 76

func TestSplitDoublesTheBorderOfThePaneWithTheKeyboard(t *testing.T) {
	e := newFocusEnv(t)
	e.p.focused = true
	e.draw()
	for _, c := range []struct {
		x, y int
		want rune
	}{{panelLeft, 0, '╔'}, {119, 0, '╗'}, {panelLeft, 9, '╚'}, {119, 9, '╝'}, {panelLeft, 4, '║'}, {119, 4, '║'}, {100, 9, '═'}} {
		r, fg := e.cell(c.x, c.y)
		assert.Equal(t, c.want, r, "%d,%d", c.x, c.y)
		assert.Equal(t, focusRed, fg)
	}
	r, _ := e.cell(0, 0)
	assert.Equal(t, '┌', r, "the other pane keeps its light border")
	r, fg := e.cell(panelLeft-1, 0)
	assert.Equal(t, '┐', r)
	assert.NotEqual(t, focusRed, fg)
	var title strings.Builder
	for x := panelLeft + 1; x < 119; x++ {
		r, fg := e.cell(x, 0)
		if r != '═' {
			title.WriteRune(r)
			assert.NotEqual(t, focusRed, fg, "title color is left alone")
		}
	}
	assert.Equal(t, "agent", title.String())
}

func TestSplitFocusFollowsKeyAndClickBack(t *testing.T) {
	e := newFocusEnv(t)
	e.c.focused = true
	e.draw()
	r, fg := e.cell(0, 0)
	assert.Equal(t, '╔', r)
	assert.Equal(t, focusRed, fg)
	r, _ = e.cell(panelLeft, 0)
	assert.Equal(t, '┌', r)

	// a key hands the keyboard over, as the app does
	e.c.focused, e.p.focused = false, true
	e.draw()
	r, _ = e.cell(panelLeft, 0)
	assert.Equal(t, '╔', r)

	// and a click on the views hands it back
	click := tcell.NewEventMouse(5, 5, tcell.Button1, tcell.ModNone)
	focus := func(p tview.Primitive) {
		e.c.focused, e.p.focused = p == e.c, p == e.p
	}
	consumed, _ := e.s.MouseHandler()(tview.MouseLeftClick, click, focus)
	require.True(t, consumed)
	e.draw()
	r, _ = e.cell(0, 0)
	assert.Equal(t, '╔', r)
	r, _ = e.cell(panelLeft, 0)
	assert.Equal(t, '┌', r, "a stale double border does not stay behind")

	// and a click on the panel takes it again
	click = tcell.NewEventMouse(100, 5, tcell.Button1, tcell.ModNone)
	consumed, _ = e.s.MouseHandler()(tview.MouseLeftClick, click, focus)
	require.True(t, consumed)
	e.draw()
	r, _ = e.cell(panelLeft, 0)
	assert.Equal(t, '╔', r)
	r, _ = e.cell(0, 0)
	assert.Equal(t, '┌', r)
}

func TestSplitLeavesBorderlessContentAlone(t *testing.T) {
	e := newFocusEnv(t)
	e.c.SetBorder(false)
	e.c.focused = true
	e.draw()
	r, _ := e.cell(0, 0)
	assert.Equal(t, ' ', r)
	r, _ = e.cell(panelLeft, 0)
	assert.Equal(t, '┌', r)
}

// ruled draws line runes along its edges, as a table or a code block may, with
// no border of its own.
type ruled struct {
	*tview.Box
	focused bool
}

func (r *ruled) Focus(func(tview.Primitive)) { r.focused = true }
func (r *ruled) Blur()                       { r.focused = false }
func (r *ruled) HasFocus() bool              { return r.focused }

func (r *ruled) Draw(screen tcell.Screen) {
	x, y, w, h := r.GetRect()
	for i := range w {
		screen.SetContent(x+i, y, '─', nil, tcell.StyleDefault)
		screen.SetContent(x+i, y+h-1, '─', nil, tcell.StyleDefault)
	}
	for j := range h {
		screen.SetContent(x, y+j, '│', nil, tcell.StyleDefault)
		screen.SetContent(x+w-1, y+j, '│', nil, tcell.StyleDefault)
	}
}

func TestSplitLeavesContentThatDrawsLinesAlone(t *testing.T) {
	e := newFocusEnv(t)
	c := &ruled{Box: tview.NewBox(), focused: true}
	e.s = newAgentSplit(c, e.p)
	e.s.shown = true
	e.s.focusColor = func() tcell.Color { return focusRed }
	e.s.SetRect(0, 0, 120, 10)
	e.draw()

	for _, at := range [][2]int{{0, 0}, {0, 5}, {5, 0}, {5, 9}} {
		r, _ := e.cell(at[0], at[1])
		assert.Contains(t, "─│", string(r), "content at %v is not a border", at)
	}
}

func TestSplitNeitherSideFocusedKeepsLightBorders(t *testing.T) {
	e := newFocusEnv(t)
	e.draw()
	for _, x := range []int{0, panelLeft} {
		r, _ := e.cell(x, 0)
		assert.Equal(t, '┌', r)
	}
}

func TestSplitOnePaneOnlyIsUnchanged(t *testing.T) {
	e := newFocusEnv(t)
	e.c.focused = true
	e.s.shown = false
	e.draw()
	r, _ := e.cell(0, 0)
	assert.Equal(t, '┌', r, "panel hidden")

	e.s.shown = true
	e.p.focused, e.c.focused = true, false
	e.s.SetRect(0, 0, 80, 10)
	e.scr.SetSize(80, 10)
	e.draw()
	r, _ = e.cell(0, 0)
	assert.Equal(t, '┌', r, "takeover")
}

func TestSplitTinySizesDoNotPanic(t *testing.T) {
	e := newFocusEnv(t)
	e.p.focused = true
	for _, h := range []int{0, 1, 2} {
		e.s.SetRect(0, 0, 120, h)
		assert.NotPanics(t, e.draw)
	}
	e.s.markFocused(e.scr, 0, 0, 1, 1)
}

func TestSplitWithoutAColorStillDoubles(t *testing.T) {
	e := newFocusEnv(t)
	e.s.focusColor = nil
	e.p.focused = true
	e.draw()
	r, _ := e.cell(panelLeft, 0)
	assert.Equal(t, '╔', r)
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
