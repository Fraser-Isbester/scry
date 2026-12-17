// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/provider"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/mattn/go-runewidth"
)

const (
	// tabRailCols is the number of extra columns reserved to the right of the
	// main/drawer pane for the 4-column tab ear (column 0 shares the right spine).
	tabRailCols = 3
	// tabEarHeight is the height of one tab ear (top border, number, glyph, bottom border).
	tabEarHeight = 4
	// summaryTimeout is the max duration for an async light-model summary call.
	summaryTimeout = 3 * time.Second
	// summaryMaxTokens bounds the light-model summary response.
	summaryMaxTokens = 16
	// summaryPrompt instructs the light model to produce a 2-4 word lowercase label.
	summaryPrompt = "Summarize this Kubernetes task in 2-4 lowercase words, no punctuation."
)

// agentTabState is the glanceable status of one agent tab.
type agentTabState int

const (
	tabStateIdle agentTabState = iota
	tabStateWorking
	tabStateNeedsYou
	tabStateUnread
	tabStateError
)

// agentTab is the view model for one tab on the right-edge rail and inner strip.
type agentTab struct {
	Index   int // 1-based tab number
	ID      string
	Summary string
	State   agentTabState
	Active  bool
	Spin    int
	Busy    bool
}

// tabGlyphAndStyle returns the status glyph and style for a tab state.
func tabGlyphAndStyle(state agentTabState, spin int, noIcons bool, s *config.Styles) (string, tcell.Style) {
	bg := s.BgColor()
	fr := s.Frame()
	st := func(c tcell.Color) tcell.Style { return tcell.StyleDefault.Foreground(c).Background(bg) }

	switch state {
	case tabStateWorking:
		ff := spinnerFrames
		if noIcons {
			ff = spinnerFramesASCII
		}
		return ff[spin%len(ff)], st(fr.Status.HighlightColor.Color())
	case tabStateNeedsYou:
		return "!", st(fr.Status.PendingColor.Color()).Bold(true)
	case tabStateUnread:
		if noIcons {
			return "*", st(fr.Status.NewColor.Color())
		}
		return "●", st(fr.Status.NewColor.Color())
	case tabStateError:
		if noIcons {
			return "x", st(fr.Status.ErrorColor.Color())
		}
		return "×", st(fr.Status.ErrorColor.Color())
	default:
		if noIcons {
			return ".", st(fr.Border.FgColor.Color()).Dim(true)
		}
		return "·", st(fr.Border.FgColor.Color()).Dim(true)
	}
}

// tabStateLabel returns a short human-readable label for the hover preview pill.
func tabStateLabel(state agentTabState) string {
	switch state {
	case tabStateWorking:
		return "working"
	case tabStateNeedsYou:
		return "needs approval"
	case tabStateUnread:
		return "done"
	case tabStateError:
		return "error"
	default:
		return "idle"
	}
}

// agentTabRail draws persistent integrated right-edge agent tabs sharing the
// right spine of the adjacent pane (main view when closed, drawer when open).
type agentTabRail struct {
	styles     func() *config.Styles
	noIcons    func() bool
	tabs       func() []agentTab
	drawerOpen func() bool
	onClickTab func(index int) // 1-based
	onClickNew func()

	hoverIdx int // -1 when none; 0..len(tabs)-1 for tabs; len(tabs) for '+'
	focused  bool
	focusIdx int
}

func newAgentTabRail() *agentTabRail {
	return &agentTabRail{hoverIdx: -1}
}

func (r *agentTabRail) getStyles() *config.Styles {
	if r.styles != nil {
		return r.styles()
	}
	return config.NewStyles()
}

func (r *agentTabRail) isNoIcons() bool {
	return r.noIcons != nil && r.noIcons()
}

func (r *agentTabRail) getTabs() []agentTab {
	if r.tabs != nil {
		if tt := r.tabs(); len(tt) > 0 {
			return tt
		}
	}
	// Always show at least 1 idle tab by default.
	return []agentTab{{Index: 1, State: tabStateIdle}}
}

func (r *agentTabRail) isOpen() bool {
	return r.drawerOpen != nil && r.drawerOpen()
}

// Draw renders the tab ears along the right spine of the pane rect (paneX, paneY, paneW, paneH).
// The extra 3 columns live at paneX+paneW .. paneX+paneW+tabRailCols-1, while column 0
// of each ear merges into the pane's right border at spineX = paneX + paneW - 1.
func (r *agentTabRail) Draw(screen tcell.Screen, paneX, paneY, paneW, paneH int) {
	if paneW < 2 || paneH < tabEarHeight {
		return
	}
	s := r.getStyles()
	bg := s.BgColor()
	fr := s.Frame()
	noIcons := r.isNoIcons()
	tabs := r.getTabs()
	open := r.isOpen()

	spineX := paneX + paneW - 1
	railX := paneX + paneW
	baseStyle := tcell.StyleDefault.Foreground(fr.Border.FgColor.Color()).Background(bg)
	focusBorder := tcell.StyleDefault.Foreground(fr.Border.FocusColor.Color()).Background(bg)
	dimStyle := baseStyle.Dim(true)

	// Clear the 3 rail columns first.
	for row := paneY; row < paneY+paneH; row++ {
		for col := 0; col < tabRailCols; col++ {
			screen.SetContent(railX+col, row, ' ', nil, baseStyle)
		}
	}

	// Box-drawing characters with noIcons ASCII fallback.
	hBar, vBar := '─', '│'
	topRight, botRight := '╮', '╯'
	topTee, midTee, botTee := '┬', '├', '┴'
	openTopCorner, openBotCorner := '╰', '╭'
	if noIcons {
		hBar, vBar = '-', '|'
		topRight, botRight = '+', '+'
		topTee, midTee, botTee = '+', '+', '+'
		openTopCorner, openBotCorner = '+', '+'
	}

	curY := paneY
	drawnTabs := 0
	for i, tab := range tabs {
		if curY+tabEarHeight > paneY+paneH {
			break
		}
		drawnTabs++
		active := open && tab.Active
		glyph, glyphSt := tabGlyphAndStyle(tab.State, tab.Spin, noIcons, s)

		earBorder := baseStyle
		numStyle := baseStyle
		if active {
			earBorder = focusBorder
			numStyle = focusBorder.Bold(true)
		} else if tab.State != tabStateIdle {
			earBorder = glyphSt.Bold(false)
			numStyle = glyphSt
		}

		// Top border of tab ear.
		topSpine := midTee
		if curY == paneY {
			topSpine = topTee
		}
		if active {
			if curY == paneY {
				topSpine = hBar
			} else {
				topSpine = openTopCorner
			}
		}
		screen.SetContent(spineX, curY, topSpine, nil, earBorder)
		screen.SetContent(railX, curY, hBar, nil, earBorder)
		screen.SetContent(railX+1, curY, hBar, nil, earBorder)
		screen.SetContent(railX+2, curY, topRight, nil, earBorder)

		// Row 1: tab number.
		numStr := strconv.Itoa(tab.Index)
		if active {
			screen.SetContent(spineX, curY+1, ' ', nil, earBorder)
		} else {
			screen.SetContent(spineX, curY+1, vBar, nil, baseStyle)
		}
		r0, r1 := ' ', ' '
		rr := []rune(numStr)
		if len(rr) >= 1 {
			r0 = rr[0]
		}
		if len(rr) >= 2 {
			r1 = rr[1]
		}
		screen.SetContent(railX, curY+1, r0, nil, numStyle)
		screen.SetContent(railX+1, curY+1, r1, nil, numStyle)
		screen.SetContent(railX+2, curY+1, vBar, nil, earBorder)

		// Row 2: status glyph.
		if active {
			screen.SetContent(spineX, curY+2, ' ', nil, earBorder)
		} else {
			screen.SetContent(spineX, curY+2, vBar, nil, baseStyle)
		}
		gr := firstRune(glyph)
		screen.SetContent(railX, curY+2, gr, nil, glyphSt)
		screen.SetContent(railX+1, curY+2, ' ', nil, glyphSt)
		screen.SetContent(railX+2, curY+2, vBar, nil, earBorder)

		// Bottom border of tab ear.
		botY := curY + 3
		botSpine := midTee
		if botY == paneY+paneH-1 {
			botSpine = botTee
		}
		if active {
			if botY == paneY+paneH-1 {
				botSpine = hBar
			} else {
				botSpine = openBotCorner
			}
		}
		screen.SetContent(spineX, botY, botSpine, nil, earBorder)
		screen.SetContent(railX, botY, hBar, nil, earBorder)
		screen.SetContent(railX+1, botY, hBar, nil, earBorder)
		screen.SetContent(railX+2, botY, botRight, nil, earBorder)

		curY += tabEarHeight
		_ = i
	}

	// '+' button below the last tab if room permits.
	if curY < paneY+paneH-1 {
		plusStyle := dimStyle
		if r.hoverIdx == len(tabs) {
			plusStyle = focusBorder.Bold(true)
		}
		screen.SetContent(railX, curY, ' ', nil, plusStyle)
		screen.SetContent(railX+1, curY, '+', nil, plusStyle)
		screen.SetContent(railX+2, curY, ' ', nil, plusStyle)
	}

	// Hover / focus preview pill flush-left against the hovered/focused tab's ear.
	previewIdx := r.hoverIdx
	if previewIdx < 0 && r.focused {
		previewIdx = r.focusIdx
	}
	if previewIdx >= 0 && previewIdx < drawnTabs {
		r.drawPreviewPill(screen, paneX, paneY, paneW, tabs[previewIdx], previewIdx, s, noIcons)
	}
}

func (r *agentTabRail) drawPreviewPill(screen tcell.Screen, paneX, paneY, paneW int, tab agentTab, idx int, s *config.Styles, noIcons bool) {
	spineX := paneX + paneW - 1
	pillY := paneY + idx*tabEarHeight + 1
	arrow := "◀"
	sep := "·"
	if noIcons {
		arrow = "<"
		sep = "-"
	}
	title := tab.Summary
	if title == "" {
		title = "new chat"
	}
	label := fmt.Sprintf(" %s #%d %s %s %s ", arrow, tab.Index, title, sep, tabStateLabel(tab.State))
	maxW := paneW - 2
	if maxW < 8 {
		return
	}
	if runewidth.StringWidth(label) > maxW {
		label = runewidth.Truncate(label, maxW-1, "…") + " "
	}
	lw := runewidth.StringWidth(label)
	startX := spineX - lw
	if startX < paneX+1 {
		startX = paneX + 1
	}
	_, glyphSt := tabGlyphAndStyle(tab.State, tab.Spin, noIcons, s)
	pillStyle := glyphSt.Reverse(true)
	printAt(screen, startX, pillY, lw, label, pillStyle)
}

// HandleMouse processes hover and click events on the tab rail.
func (r *agentTabRail) HandleMouse(action tview.MouseAction, evt *tcell.EventMouse, paneX, paneY, paneW, paneH int) bool {
	if evt == nil || paneW < 2 || paneH < tabEarHeight {
		return false
	}
	mx, my := evt.Position()
	spineX := paneX + paneW - 1
	railEndX := paneX + paneW + tabRailCols - 1
	inRail := mx >= spineX && mx <= railEndX && my >= paneY && my < paneY+paneH

	if !inRail {
		if action == tview.MouseMove && r.hoverIdx != -1 {
			r.hoverIdx = -1
		}
		return false
	}

	tabs := r.getTabs()
	maxTabs := paneH / tabEarHeight
	shownTabs := min(len(tabs), maxTabs)
	relY := my - paneY
	tabIdx := relY / tabEarHeight
	plusY := shownTabs * tabEarHeight

	hitIdx := -1
	switch {
	case tabIdx >= 0 && tabIdx < shownTabs:
		hitIdx = tabIdx
	case relY == plusY && plusY < paneH-1:
		hitIdx = len(tabs)
	}

	switch action {
	case tview.MouseMove:
		r.hoverIdx = hitIdx
		return false
	case tview.MouseLeftClick:
		if hitIdx >= 0 && hitIdx < shownTabs {
			if r.onClickTab != nil {
				r.onClickTab(tabs[hitIdx].Index)
			}
			return true
		}
		if hitIdx == len(tabs) {
			if r.onClickNew != nil {
				r.onClickNew()
			}
			return true
		}
	}

	return false
}

// ------------------------------------------------------------------ summaries

// truncatePromptSummary produces an instant 3-4 word lowercase summary from
// the first user prompt with zero latency.
func truncatePromptSummary(prompt string) string {
	return cleanSummary(prompt)
}

// cleanSummary normalizes text into 2-4 lowercase words without punctuation.
func cleanSummary(s string) string {
	var words []string
	for _, f := range strings.Fields(s) {
		cleaned := strings.TrimFunc(f, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
		})
		if cleaned == "" {
			continue
		}
		words = append(words, strings.ToLower(cleaned))
		if len(words) == 4 {
			break
		}
	}
	out := strings.Join(words, " ")
	if runewidth.StringWidth(out) > 28 {
		out = runewidth.Truncate(out, 28, "…")
	}
	return out
}

// summarizeWithLightModel calls the light model (or active model if none) to
// produce a 2-4 word lowercase summary of prompt. Failures are returned to the
// caller to be silently ignored.
func summarizeWithLightModel(ctx context.Context, cfg *config.Agent, findLight func(context.Context) (string, error), prompt string) (string, error) {
	if cfg == nil {
		return "", errors.New("no agent config")
	}
	ctx, cancel := context.WithTimeout(ctx, summaryTimeout)
	defer cancel()

	cp := *cfg
	if findLight != nil {
		if id, err := findLight(ctx); err == nil && id != "" {
			cp.Model = id
		}
	}
	prov, err := provider.New(&cp, nil)
	if err != nil {
		return "", err
	}
	stream, err := prov.Stream(ctx, agent.Request{
		System:    summaryPrompt,
		Messages:  []agent.Message{{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: prompt}}}},
		MaxTokens: summaryMaxTokens,
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = stream.Close() }()

	var b strings.Builder
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if ev.Kind == agent.StreamText {
			b.WriteString(ev.Text)
		}
		if ev.Kind == agent.StreamDone {
			if b.Len() == 0 {
				for _, blk := range ev.Message.Blocks {
					if blk.Kind == agent.BlockText {
						b.WriteString(blk.Text)
					}
				}
			}
			break
		}
	}
	out := cleanSummary(b.String())
	if out == "" {
		return "", errors.New("empty summary")
	}
	return out, nil
}
