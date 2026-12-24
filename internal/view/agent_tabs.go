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
	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/provider"
	"github.com/fraser-isbester/scry/internal/config"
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

type railRunes struct {
	hBar, vBar                   rune
	topRight, botRight           rune
	topTee, midTee, botTee       rune
	openTopCorner, openBotCorner rune
}

func getRailRunes(noIcons bool) railRunes {
	if noIcons {
		return railRunes{
			hBar: '-', vBar: '|',
			topRight: '+', botRight: '+',
			topTee: '+', midTee: '+', botTee: '+',
			openTopCorner: '+', openBotCorner: '+',
		}
	}
	return railRunes{
		hBar: '─', vBar: '│',
		topRight: '╮', botRight: '╯',
		topTee: '┬', midTee: '├', botTee: '┴',
		openTopCorner: '╰', openBotCorner: '╭',
	}
}

func getDoubleRailRunes() railRunes {
	return railRunes{
		hBar: '═', vBar: '║',
		topRight: '╗', botRight: '╝',
		topTee: '╦', midTee: '╠', botTee: '╩',
		openTopCorner: '╚', openBotCorner: '╔',
	}
}

// visibleTabWindow returns the [start, end) slice of tabs that fit in paneH
// while keeping the active tab visible and reserving 1 row for the '+' button.
func visibleTabWindow(tabs []agentTab, paneH int) (start, end int) {
	if len(tabs) == 0 || paneH < tabEarHeight {
		return 0, 0
	}
	// Reserve 1 row for '+' whenever there is room for at least 1 tab + '+'.
	availH := paneH
	if paneH >= tabEarHeight+1 {
		availH = paneH - 1
	}
	maxTabs := availH / tabEarHeight
	if maxTabs < 1 {
		maxTabs = 1
	}
	if len(tabs) <= maxTabs {
		return 0, len(tabs)
	}
	activeIdx := 0
	for i := range tabs {
		if tabs[i].Active {
			activeIdx = i
			break
		}
	}
	start = max(activeIdx-maxTabs+1, 0)
	if start+maxTabs > len(tabs) {
		start = len(tabs) - maxTabs
	}
	return start, start + maxTabs
}

// agentTabRail draws persistent integrated right-edge agent tabs sharing the
// right spine of the adjacent pane (main view when closed, drawer when open).
type agentTabRail struct {
	styles     func() *config.Styles
	noIcons    func() bool
	tabs       func() []agentTab
	drawerOpen func() bool
	focusColor func() tcell.Color
	onClickTab func(index int) // 1-based
	onClickNew func()

	hoverIdx int // -1 when none; 0..len(visible)-1 for visible tabs; len(visible) for '+'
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
	focusFg := fr.Border.FocusColor.Color()
	if r.focusColor != nil {
		focusFg = r.focusColor()
	}
	focusBorder := tcell.StyleDefault.Foreground(focusFg).Background(bg)
	activeBorder := focusBorder
	doubleActive := false
	if open {
		if sr, _, st, _ := screen.GetContent(spineX, paneY); isPaneBorderRune(sr) {
			activeBorder = st
			doubleActive = !noIcons && isDoubleBorderRune(sr)
		}
	}

	for row := paneY; row < paneY+paneH; row++ {
		for col := range tabRailCols {
			screen.SetContent(railX+col, row, ' ', nil, baseStyle)
		}
	}

	rr := getRailRunes(noIcons)
	activeRR := rr
	if doubleActive {
		activeRR = getDoubleRailRunes()
	}
	start, end := visibleTabWindow(tabs, paneH)
	visible := tabs[start:end]

	curY := paneY
	for i := range visible {
		drawTabEar(screen, spineX, railX, curY, paneY, paneH, &visible[i], open, noIcons, s, baseStyle, activeBorder, rr, activeRR)
		curY += tabEarHeight
	}

	if curY < paneY+paneH {
		plusStyle := baseStyle.Dim(true)
		if r.hoverIdx == len(visible) {
			plusStyle = focusBorder.Bold(true)
		}
		screen.SetContent(railX, curY, ' ', nil, plusStyle)
		screen.SetContent(railX+1, curY, '+', nil, plusStyle)
		screen.SetContent(railX+2, curY, ' ', nil, plusStyle)
	}

	previewIdx := r.hoverIdx
	if previewIdx < 0 && r.focused {
		previewIdx = r.focusIdx
	}
	if previewIdx >= 0 && previewIdx < len(visible) {
		drawPreviewPill(screen, paneX, paneY, paneW, &visible[previewIdx], previewIdx, s, noIcons)
	}
}

func isPaneBorderRune(r rune) bool {
	switch r {
	case '┐', '╗', '│', '║', '─', '═', '+':
		return true
	default:
		return false
	}
}

func isDoubleBorderRune(r rune) bool {
	switch r {
	case '╗', '║', '═':
		return true
	default:
		return false
	}
}

// firstTwoRunes returns the first two runes of s, blanks for what it lacks.
func firstTwoRunes(s string) (r0, r1 rune) {
	rr := append([]rune(s), ' ', ' ')

	return rr[0], rr[1]
}

func drawTabEar(
	screen tcell.Screen,
	spineX, railX, curY, paneY, paneH int,
	tab *agentTab,
	open, noIcons bool,
	s *config.Styles,
	baseStyle, focusBorder tcell.Style,
	rr, activeRR railRunes,
) {
	active := open && tab.Active
	glyph, glyphSt := tabGlyphAndStyle(tab.State, tab.Spin, noIcons, s)

	earRR := rr
	earBorder := baseStyle
	numStyle := baseStyle
	if active {
		earRR = activeRR
		earBorder = focusBorder
		numStyle = focusBorder.Bold(true)
	} else if tab.State != tabStateIdle {
		earBorder = glyphSt.Bold(false)
		numStyle = glyphSt
	}

	topSpine := earRR.midTee
	if curY == paneY {
		topSpine = earRR.topTee
	}
	spineStyle := earBorder
	spineVBar := earRR.vBar
	spineVStyle := baseStyle
	if !active && activeRR.vBar == '║' {
		// Keep the focused drawer's double-line right border continuous.
		spineStyle = focusBorder
		spineVBar = activeRR.vBar
		spineVStyle = focusBorder
		if curY == paneY {
			topSpine = activeRR.topTee
		} else {
			topSpine = activeRR.midTee
		}
	}
	if active {
		if curY == paneY {
			topSpine = earRR.hBar
		} else {
			topSpine = earRR.openTopCorner
		}
	}
	screen.SetContent(spineX, curY, topSpine, nil, spineStyle)
	screen.SetContent(railX, curY, earRR.hBar, nil, earBorder)
	screen.SetContent(railX+1, curY, earRR.hBar, nil, earBorder)
	screen.SetContent(railX+2, curY, earRR.topRight, nil, earBorder)

	if active {
		screen.SetContent(spineX, curY+1, ' ', nil, earBorder)
	} else {
		screen.SetContent(spineX, curY+1, spineVBar, nil, spineVStyle)
	}
	r0, r1 := firstTwoRunes(strconv.Itoa(tab.Index))
	screen.SetContent(railX, curY+1, r0, nil, numStyle)
	screen.SetContent(railX+1, curY+1, r1, nil, numStyle)
	screen.SetContent(railX+2, curY+1, earRR.vBar, nil, earBorder)

	if active {
		screen.SetContent(spineX, curY+2, ' ', nil, earBorder)
	} else {
		screen.SetContent(spineX, curY+2, spineVBar, nil, spineVStyle)
	}
	screen.SetContent(railX, curY+2, firstRune(glyph), nil, glyphSt)
	screen.SetContent(railX+1, curY+2, ' ', nil, glyphSt)
	screen.SetContent(railX+2, curY+2, earRR.vBar, nil, earBorder)

	botY := curY + 3
	botSpine := earRR.midTee
	if botY == paneY+paneH-1 {
		botSpine = earRR.botTee
	}
	botSpineStyle := earBorder
	if !active && activeRR.vBar == '║' {
		botSpineStyle = focusBorder
		if botY == paneY+paneH-1 {
			botSpine = activeRR.botTee
		} else {
			botSpine = activeRR.midTee
		}
	}
	if active {
		if botY == paneY+paneH-1 {
			botSpine = earRR.hBar
		} else {
			botSpine = earRR.openBotCorner
		}
	}
	screen.SetContent(spineX, botY, botSpine, nil, botSpineStyle)
	screen.SetContent(railX, botY, earRR.hBar, nil, earBorder)
	screen.SetContent(railX+1, botY, earRR.hBar, nil, earBorder)
	screen.SetContent(railX+2, botY, earRR.botRight, nil, earBorder)
}

func drawPreviewPill(screen tcell.Screen, paneX, paneY, paneW int, tab *agentTab, idx int, s *config.Styles, noIcons bool) {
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
			return true
		}
		return false
	}

	tabs := r.getTabs()
	start, end := visibleTabWindow(tabs, paneH)
	visible := tabs[start:end]
	relY := my - paneY
	tabIdx := relY / tabEarHeight
	plusY := len(visible) * tabEarHeight

	hitIdx := -1
	switch {
	case tabIdx >= 0 && tabIdx < len(visible):
		hitIdx = tabIdx
	case relY == plusY && plusY < paneH:
		hitIdx = len(visible)
	}

	switch action {
	case tview.MouseMove:
		if r.hoverIdx != hitIdx {
			r.hoverIdx = hitIdx
			return true
		}
		return false
	case tview.MouseLeftClick:
		if hitIdx >= 0 && hitIdx < len(visible) {
			if r.onClickTab != nil {
				r.onClickTab(visible[hitIdx].Index)
			}
			return true
		}
		if hitIdx == len(visible) {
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
				for i := range ev.Message.Blocks {
					if ev.Message.Blocks[i].Kind == agent.BlockText {
						b.WriteString(ev.Message.Blocks[i].Text)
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
