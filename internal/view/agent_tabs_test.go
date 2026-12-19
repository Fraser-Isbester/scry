// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func screenRowText(s tcell.SimulationScreen, y, x0, x1 int) string {
	var b strings.Builder
	for x := x0; x < x1; x++ {
		r, _, _, _ := s.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestAgentTabRailClosedAndOpenMergedSpine(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	screen.SetSize(80, 20)

	styles := config.NewStyles()
	rail := newAgentTabRail()
	rail.styles = func() *config.Styles { return styles }
	rail.tabs = func() []agentTab {
		return []agentTab{
			{Index: 1, Summary: "crashloop", State: tabStateUnread, Active: false},
			{Index: 2, Summary: "gpu drain", State: tabStateWorking, Active: true, Spin: 0},
			{Index: 3, Summary: "mtls check", State: tabStateNeedsYou, Active: false},
		}
	}

	// 1. Drawer closed: all tabs recessed behind the spine.
	rail.drawerOpen = func() bool { return false }
	box := tview.NewBox().SetBorder(true)
	box.SetRect(0, 0, 77, 20)
	box.Draw(screen)
	rail.Draw(screen, 0, 0, 77, 20)

	assert.Equal(t, "┬──╮", screenRowText(screen, 0, 76, 80))
	assert.Equal(t, "│1 │", screenRowText(screen, 1, 76, 80))
	assert.Equal(t, "│● │", screenRowText(screen, 2, 76, 80))
	assert.Equal(t, "├──╯", screenRowText(screen, 3, 76, 80))

	assert.Equal(t, "├──╮", screenRowText(screen, 4, 76, 80))
	assert.Equal(t, "│2 │", screenRowText(screen, 5, 76, 80))
	assert.Equal(t, "│⠋ │", screenRowText(screen, 6, 76, 80))
	assert.Equal(t, "├──╯", screenRowText(screen, 7, 76, 80))

	assert.Equal(t, "├──╮", screenRowText(screen, 8, 76, 80))
	assert.Equal(t, "│3 │", screenRowText(screen, 9, 76, 80))
	assert.Equal(t, "│! │", screenRowText(screen, 10, 76, 80))
	assert.Equal(t, "├──╯", screenRowText(screen, 11, 76, 80))
	assert.Equal(t, " + ", screenRowText(screen, 12, 77, 80))

	// 2. Drawer open: active tab #2 removes the dividing spine (╰──╮ / open / ╭──╯).
	rail.drawerOpen = func() bool { return true }
	box.Draw(screen)
	rail.Draw(screen, 0, 0, 77, 20)

	assert.Equal(t, "╰──╮", screenRowText(screen, 4, 76, 80))
	assert.Equal(t, " 2 │", screenRowText(screen, 5, 76, 80))
	assert.Equal(t, " ⠋ │", screenRowText(screen, 6, 76, 80))
	assert.Equal(t, "╭──╯", screenRowText(screen, 7, 76, 80))
	// Inactive tab #1 stays recessed.
	assert.Equal(t, "│1 │", screenRowText(screen, 1, 76, 80))
}

func TestAgentTabRailNoIconsAndStatusGlyphs(t *testing.T) {
	styles := config.NewStyles()
	cases := []struct {
		state   agentTabState
		spin    int
		fancy   string
		ascii   string
		noIcons bool
	}{
		{tabStateIdle, 0, "·", ".", false},
		{tabStateWorking, 0, "⠋", "|", false},
		{tabStateWorking, 1, "⠙", "/", false},
		{tabStateNeedsYou, 0, "!", "!", false},
		{tabStateUnread, 0, "●", "*", false},
		{tabStateError, 0, "×", "x", false},
	}
	for _, tc := range cases {
		g, _ := tabGlyphAndStyle(tc.state, tc.spin, false, styles)
		assert.Equal(t, tc.fancy, g)
		ga, _ := tabGlyphAndStyle(tc.state, tc.spin, true, styles)
		assert.Equal(t, tc.ascii, ga)
	}

	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	screen.SetSize(40, 10)

	rail := newAgentTabRail()
	rail.styles = func() *config.Styles { return styles }
	rail.noIcons = func() bool { return true }
	rail.Draw(screen, 0, 0, 37, 10)

	assert.Equal(t, "+--+", screenRowText(screen, 0, 36, 40))
	assert.Equal(t, "|1 |", screenRowText(screen, 1, 36, 40))
	assert.Equal(t, "|. |", screenRowText(screen, 2, 36, 40))
	assert.Equal(t, "+--+", screenRowText(screen, 3, 36, 40))
}

func TestAgentTabRailHoverPreviewAndMouseClicks(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	screen.SetSize(60, 15)

	styles := config.NewStyles()
	rail := newAgentTabRail()
	rail.styles = func() *config.Styles { return styles }
	rail.tabs = func() []agentTab {
		return []agentTab{
			{Index: 1, Summary: "istio mtls check", State: tabStateNeedsYou},
		}
	}

	var clickedTab int
	var clickedNew bool
	rail.onClickTab = func(idx int) { clickedTab = idx }
	rail.onClickNew = func() { clickedNew = true }

	// Hover over tab 1 (x=58, y=1).
	rail.HandleMouse(tview.MouseMove, tcell.NewEventMouse(58, 1, tcell.ButtonNone, tcell.ModNone), 0, 0, 57, 15)
	assert.Equal(t, 0, rail.hoverIdx)

	rail.Draw(screen, 0, 0, 57, 15)
	row1 := screenRowText(screen, 1, 0, 57)
	assert.Contains(t, row1, "◀ #1 istio mtls check · needs approval")

	// Click tab 1.
	consumed := rail.HandleMouse(tview.MouseLeftClick, tcell.NewEventMouse(58, 1, tcell.Button1, tcell.ModNone), 0, 0, 57, 15)
	assert.True(t, consumed)
	assert.Equal(t, 1, clickedTab)

	// Click '+' at y=4.
	consumed = rail.HandleMouse(tview.MouseLeftClick, tcell.NewEventMouse(58, 4, tcell.Button1, tcell.ModNone), 0, 0, 57, 15)
	assert.True(t, consumed)
	assert.True(t, clickedNew)
}

func TestAgentTabKeybindingsAndClose(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)

	// Default rail has 1 idle tab before any session is created.
	tabs := e.app.agentTabs()
	require.Len(t, tabs, 1)
	assert.Equal(t, tabStateIdle, tabs[0].State)

	// Alt-1 opens drawer and creates session 1.
	e.app.keyboard(tcell.NewEventKey(tcell.KeyRune, '1', tcell.ModAlt))
	assert.True(t, e.app.agentBody.shown)
	require.Len(t, e.app.agentSessions, 1)

	// Spawn a 2nd session.
	e.app.newAgentSession()
	require.Len(t, e.app.agentSessions, 2)
	assert.Equal(t, e.app.agentSessions[1].ID, e.app.activeSessionID)

	// Alt-1 jumps back to session 1 even while drawer is focused.
	e.app.keyboard(tcell.NewEventKey(tcell.KeyRune, '1', tcell.ModAlt))
	assert.Equal(t, e.app.agentSessions[0].ID, e.app.activeSessionID)

	// Clicking active tab toggles drawer closed.
	e.app.clickAgentTab(1)
	assert.False(t, e.app.agentBody.shown)

	// Clicking tab 2 reopens drawer on tab 2.
	e.app.clickAgentTab(2)
	assert.True(t, e.app.agentBody.shown)
	assert.Equal(t, e.app.agentSessions[1].ID, e.app.activeSessionID)

	// Ctrl-W closes idle active tab immediately.
	e.app.closeActiveAgentTab()
	require.Len(t, e.app.agentSessions, 1)

	// Closing the last tab hides the drawer and resets rail to 1 fresh idle tab.
	e.app.closeActiveAgentTab()
	assert.Empty(t, e.app.agentSessions)
	assert.False(t, e.app.agentBody.shown)
	tabs = e.app.agentTabs()
	require.Len(t, tabs, 1)
	assert.Equal(t, tabStateIdle, tabs[0].State)
}

func TestAgentTabSummaryInstantAndAsyncFallback(t *testing.T) {
	assert.Equal(t, "check crashlooping pods in", truncatePromptSummary("Check CrashLooping pods in checkout-prod!"))
	assert.Equal(t, "istio mtls check", cleanSummary("  Istio mTLS check.  "))

	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)

	// 1. Async refinement succeeds.
	uiCh := make(chan func(), 4)
	e.app.agentUI = func(f func()) { uiCh <- f }
	e.app.agentSummarize = func(_ context.Context, _ *config.Agent, _ string) (string, error) {
		return "Checkout CrashLoop Triage!", nil
	}
	e.app.showAgent(true)
	require.Len(t, e.app.agentSessions, 1)
	sess := e.app.agentSessions[0]

	onAgentPrompt(sess, "Why are checkout pods crashlooping right now?")
	// Instant fallback is set synchronously.
	assert.Equal(t, "why are checkout pods", sess.Summary)
	e.app.onAgentTurnEnd(sess, 0)

	select {
	case fn := <-uiCh:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async summary")
	}
	assert.Equal(t, "checkout crashloop triage", sess.Summary)

	// 2. Async refinement fails silently: keeps instant fallback, no error flash.
	e.app.newAgentSession()
	sess2 := e.app.agentSessions[1]
	failDone := make(chan struct{})
	e.app.agentSummarize = func(_ context.Context, _ *config.Agent, _ string) (string, error) {
		defer close(failDone)
		return "", errors.New("boom")
	}
	flashesBefore := len(e.flashed())
	onAgentPrompt(sess2, "Drain gpu-worker-0 safely")
	assert.Equal(t, "drain gpu-worker-0 safely", sess2.Summary)
	e.app.onAgentTurnEnd(sess2, 0)
	select {
	case <-failDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for failed summary")
	}
	assert.Equal(t, "drain gpu-worker-0 safely", sess2.Summary)
	assert.Len(t, e.flashed(), flashesBefore)
}

func TestQuitWhileAgentBusyConfirms(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)

	e.app.showAgent(true)
	require.Len(t, e.app.agentSessions, 1)
	assert.False(t, e.app.anyAgentBusy())

	// Mark the session busy.
	e.app.agentSessions[0].Panel.setBusy(true)
	assert.True(t, e.app.anyAgentBusy())

	// requestQuit should open a confirmation dialog instead of exiting.
	e.app.requestQuit()
	assert.True(t, e.app.quitConfirming)
	assert.True(t, e.app.Main.IsTopDialog())
}

func TestAgentTabRailActiveBorderMatchesDrawerOutline(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(160, 30)

	styles := config.NewStyles()
	focusColor := styles.Frame().Status.HighlightColor.Color()
	require.NotEqual(t, styles.Frame().Border.FocusColor.Color(), focusColor, "test requires distinct focusColor from Border.FocusColor")

	content := tview.NewBox().SetBorder(true)
	panel := tview.NewBox().SetBorder(true)
	panel.SetBorderColor(styles.Frame().Border.FgColor.Color())
	panel.SetBorderFocusColor(styles.Frame().Border.FocusColor.Color())
	panel.Focus(func(tview.Primitive) {})

	split := newAgentSplit(content, panel)
	split.shown = true
	split.focusColor = func() tcell.Color { return focusColor }

	rail := newAgentTabRail()
	rail.styles = func() *config.Styles { return styles }
	rail.drawerOpen = func() bool { return split.shown }
	rail.focusColor = split.focusColor
	rail.tabs = func() []agentTab {
		return []agentTab{
			{Index: 1, Summary: "first", State: tabStateIdle, Active: false},
			{Index: 2, Summary: "second", State: tabStateIdle, Active: true},
		}
	}
	split.rail = rail

	split.SetRect(0, 0, 160, 30)
	split.Draw(screen)

	paneX, paneY, paneW, _ := panel.GetRect()
	spineX := paneX + paneW - 1
	railX := paneX + paneW

	// Drawer outline style at top-left corner of the focused panel.
	_, _, drawerOutlineStyle, _ := screen.GetContent(paneX, paneY)
	drawerFg, _, _ := drawerOutlineStyle.Decompose()
	assert.Equal(t, focusColor, drawerFg, "focused drawer outline should use focusColor")

	// Active tab #2 sits at rows 4..7: ╚══╗ /  2 ║ /  · ║ / ╔══╝.
	earCells := []struct {
		x, y int
		want rune
	}{
		{spineX, 4, '╚'},
		{railX, 4, '═'},
		{railX + 1, 4, '═'},
		{railX + 2, 4, '╗'},
		{railX + 2, 5, '║'},
		{railX + 2, 6, '║'},
		{spineX, 7, '╔'},
		{railX, 7, '═'},
		{railX + 1, 7, '═'},
		{railX + 2, 7, '╝'},
	}
	for _, c := range earCells {
		gotRune, _, gotStyle, _ := screen.GetContent(c.x, c.y)
		assert.Equal(t, c.want, gotRune, "cell (%d,%d)", c.x, c.y)
		assert.Equal(t, drawerOutlineStyle, gotStyle, "active tab ear border at (%d,%d) must match drawer outline style", c.x, c.y)
	}

	// Active tab #1 at paneY sits at rows 0..3: ═══╗ /  1 ║ /  · ║ / ╔══╝.
	rail.tabs = func() []agentTab {
		return []agentTab{
			{Index: 1, Summary: "first", State: tabStateIdle, Active: true},
			{Index: 2, Summary: "second", State: tabStateIdle, Active: false},
		}
	}
	split.Draw(screen)
	assert.Equal(t, "═══╗", screenRowText(screen, 0, spineX, railX+3))
	assert.Equal(t, " 1 ║", screenRowText(screen, 1, spineX, railX+3))
	assert.Equal(t, " · ║", screenRowText(screen, 2, spineX, railX+3))
	assert.Equal(t, "╔══╝", screenRowText(screen, 3, spineX, railX+3))
}

func TestHeaderWordmarkVisibleWhenAgentDrawerOpen(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(120, 40)

	e.ctrlX()
	require.True(t, e.app.agentFocused())
	assert.True(t, e.app.headerData().AgentOpen)

	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(120, 6)

	h := e.app.slimHeader()
	h.SetRect(0, 0, 120, 3)
	h.Draw(screen)

	row0 := strings.TrimRight(screenRowText(screen, 0, 0, 120), " ")
	assert.True(t, strings.HasSuffix(row0, "BOSUN"), "header row 0 must keep BOSUN wordmark visible when agent drawer is open: %q", row0)
}

func TestAgentTabCycleKeybindingsAndStatusHint(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)

	e.app.showAgent(true)
	e.app.newAgentSession()
	e.app.newAgentSession()
	require.Len(t, e.app.agentSessions, 3)
	// Active is session 3 (index 2).
	assert.Equal(t, e.app.agentSessions[2].ID, e.app.activeSessionID)

	// Ctrl-] cycles forward (3 -> 1 -> 2).
	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyCtrlRightSq, 0, tcell.ModCtrl), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[0].ID, e.app.activeSessionID)

	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyCtrlRightSq, 0, tcell.ModCtrl), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[1].ID, e.app.activeSessionID)

	// Ctrl-P cycles backward (2 -> 1 -> 3).
	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyCtrlP, 0, tcell.ModCtrl), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[0].ID, e.app.activeSessionID)

	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyCtrlP, 0, tcell.ModCtrl), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[2].ID, e.app.activeSessionID)

	// Alt-Right / Alt-Left also cycle.
	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModAlt), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[0].ID, e.app.activeSessionID)

	e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModAlt), func(tview.Primitive) {})
	assert.Equal(t, e.app.agentSessions[2].ID, e.app.activeSessionID)

	// Status bar shows multi-tab navigation hint when >= 2 tabs exist.
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(80, 20)
	e.app.agentPanel.SetRect(0, 0, 80, 20)
	e.app.agentPanel.Draw(screen)

	var allText strings.Builder
	for y := range 20 {
		allText.WriteString(screenRowText(screen, y, 0, 80))
		allText.WriteByte('\n')
	}
	assert.Contains(t, allText.String(), "^]:next")
	assert.Contains(t, allText.String(), "^L:new")
	assert.Contains(t, allText.String(), "^W:close")
}
