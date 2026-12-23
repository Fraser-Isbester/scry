// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"sync"
	"syscall/js"

	"github.com/derailed/tcell/v2"
)

// xtermScreen implements tcell.Screen on top of an xterm.js terminal instance
// exposed via JS callbacks (window.__scryWrite).
type xtermScreen struct {
	mu      sync.Mutex
	w, h    int
	cells   []simCell
	events  chan tcell.Event
	quit    chan struct{}
	writeFn js.Value
	style   tcell.Style
	cx, cy  int
	showCur bool
}

type simCell struct {
	r  rune
	st tcell.Style
}

func newXtermScreen(w, h int, writeFn js.Value) *xtermScreen {
	s := &xtermScreen{
		w:       w,
		h:       h,
		cells:   make([]simCell, w*h),
		events:  make(chan tcell.Event, 128),
		quit:    make(chan struct{}),
		writeFn: writeFn,
		style:   tcell.StyleDefault,
		cx:      -1,
		cy:      -1,
	}
	s.Clear()
	return s
}

func (s *xtermScreen) Init() error { return nil }
func (s *xtermScreen) Fini() {
	select {
	case <-s.quit:
	default:
		close(s.quit)
	}
}

func (s *xtermScreen) Clear() {
	s.Fill(' ', s.style)
}

func (s *xtermScreen) Fill(r rune, st tcell.Style) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cells {
		s.cells[i] = simCell{r: r, st: st}
	}
}

func (s *xtermScreen) SetCell(x, y int, st tcell.Style, ch ...rune) {
	if len(ch) == 0 {
		s.SetContent(x, y, ' ', nil, st)
		return
	}
	s.SetContent(x, y, ch[0], ch[1:], st)
}

func (s *xtermScreen) GetContent(x, y int) (rune, []rune, tcell.Style, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x < 0 || y < 0 || x >= s.w || y >= s.h {
		return ' ', nil, tcell.StyleDefault, 1
	}
	c := s.cells[y*s.w+x]
	return c.r, nil, c.st, 1
}

func (s *xtermScreen) SetContent(x, y int, mainc rune, _ []rune, st tcell.Style) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if x < 0 || y < 0 || x >= s.w || y >= s.h {
		return
	}
	if mainc == 0 {
		mainc = ' '
	}
	s.cells[y*s.w+x] = simCell{r: mainc, st: st}
}

func (s *xtermScreen) SetStyle(st tcell.Style) {
	s.mu.Lock()
	s.style = st
	s.mu.Unlock()
}

func (s *xtermScreen) ShowCursor(x, y int) {
	s.mu.Lock()
	s.cx, s.cy, s.showCur = x, y, true
	s.mu.Unlock()
}

func (s *xtermScreen) HideCursor() {
	s.mu.Lock()
	s.showCur = false
	s.mu.Unlock()
}

func (s *xtermScreen) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w, s.h
}

func (s *xtermScreen) resize(w, h int) {
	if w < 20 {
		w = 20
	}
	if h < 10 {
		h = 10
	}
	s.mu.Lock()
	s.w, s.h = w, h
	s.cells = make([]simCell, w*h)
	for i := range s.cells {
		s.cells[i] = simCell{r: ' ', st: s.style}
	}
	s.mu.Unlock()
	s.PostEvent(tcell.NewEventResize(w, h))
}

func (s *xtermScreen) Show() { s.flush() }
func (s *xtermScreen) Sync() { s.flush() }

func (s *xtermScreen) flush() {
	s.mu.Lock()
	w, h := s.w, s.h
	cells := make([]simCell, len(s.cells))
	copy(cells, s.cells)
	cx, cy, showCur := s.cx, s.cy, s.showCur
	s.mu.Unlock()

	var b strings.Builder
	b.Grow(w * h * 4)
	b.WriteString("\x1b[?25l\x1b[H")

	var lastSt tcell.Style
	hasLast := false
	for y := range h {
		if y > 0 {
			b.WriteString("\r\n")
		}
		for x := range w {
			c := cells[y*w+x]
			if !hasLast || c.st != lastSt {
				writeANSIStyle(&b, c.st)
				lastSt = c.st
				hasLast = true
			}
			if c.r == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(c.r)
			}
		}
	}
	b.WriteString("\x1b[0m")
	if showCur && cx >= 0 && cy >= 0 && cx < w && cy < h {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", cy+1, cx+1)
	}

	if s.writeFn.Type() == js.TypeFunction {
		s.writeFn.Invoke(b.String())
	}
}

func writeANSIStyle(b *strings.Builder, st tcell.Style) {
	fg, bg, attr := st.Decompose()
	b.WriteString("\x1b[0")
	if attr&tcell.AttrBold != 0 {
		b.WriteString(";1")
	}
	if attr&tcell.AttrDim != 0 {
		b.WriteString(";2")
	}
	if attr&tcell.AttrUnderline != 0 {
		b.WriteString(";4")
	}
	if attr&tcell.AttrReverse != 0 {
		b.WriteString(";7")
	}
	if r, g, bl := fg.RGB(); r >= 0 {
		fmt.Fprintf(b, ";38;2;%d;%d;%d", r, g, bl)
	}
	if r, g, bl := bg.RGB(); r >= 0 {
		fmt.Fprintf(b, ";48;2;%d;%d;%d", r, g, bl)
	}
	b.WriteByte('m')
}

func (s *xtermScreen) ChannelEvents(ch chan<- tcell.Event, quit <-chan struct{}) {
	go func() {
		for {
			select {
			case ev := <-s.events:
				select {
				case ch <- ev:
				case <-quit:
					return
				case <-s.quit:
					return
				}
			case <-quit:
				return
			case <-s.quit:
				return
			}
		}
	}()
}

func (s *xtermScreen) PollEvent() tcell.Event {
	select {
	case ev := <-s.events:
		return ev
	case <-s.quit:
		return nil
	}
}

func (s *xtermScreen) HasPendingEvent() bool { return len(s.events) > 0 }

func (s *xtermScreen) PostEvent(ev tcell.Event) error {
	select {
	case s.events <- ev:
		return nil
	default:
		return tcell.ErrEventQFull
	}
}

func (s *xtermScreen) PostEventWait(ev tcell.Event) {
	select {
	case s.events <- ev:
	case <-s.quit:
	}
}

func (s *xtermScreen) EnableMouse(...tcell.MouseFlags)        {}
func (s *xtermScreen) DisableMouse()                          {}
func (s *xtermScreen) EnablePaste()                           {}
func (s *xtermScreen) DisablePaste()                          {}
func (s *xtermScreen) HasMouse() bool                         { return false }
func (s *xtermScreen) Colors() int                            { return 1 << 24 }
func (s *xtermScreen) CharacterSet() string                   { return "UTF-8" }
func (s *xtermScreen) CanDisplay(rune, bool) bool             { return true }
func (s *xtermScreen) Resize(int, int, int, int)              {}
func (s *xtermScreen) HasKey(tcell.Key) bool                  { return true }
func (s *xtermScreen) Beep() error                            { return nil }
func (s *xtermScreen) SetSize(int, int)                       {}
func (s *xtermScreen) LockRegion(int, int, int, int, bool)    {}
func (s *xtermScreen) Tty() (tcell.Tty, bool)                 { return nil, false }
func (s *xtermScreen) Suspend() error                         { return nil }
func (s *xtermScreen) Resume() error                          { return nil }
func (s *xtermScreen) RegisterRuneFallback(rune, string)      {}
func (s *xtermScreen) UnregisterRuneFallback(rune)            {}
func (s *xtermScreen) SetTitle(string)                        {}

// feedKey translates xterm.js onData strings into tcell.EventKey events.
func (s *xtermScreen) feedKey(data string) {
	switch data {
	case "\r", "\n":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	case "\x1b":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	case "\x7f", "\b":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	case "\t":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	case "\x1b[A":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	case "\x1b[B":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	case "\x1b[C":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	case "\x1b[D":
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModNone))
	case "\x19": // Ctrl-Y
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyCtrlY, 0, tcell.ModCtrl))
	case "\x1a": // Ctrl-Z
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyCtrlZ, 0, tcell.ModCtrl))
	case "\x03": // Ctrl-C
		_ = s.PostEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl))
	default:
		for _, r := range data {
			if r >= 1 && r <= 26 {
				_ = s.PostEvent(tcell.NewEventKey(tcell.Key(r), 0, tcell.ModCtrl))
			} else {
				_ = s.PostEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
			}
		}
	}
}
