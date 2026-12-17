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

	e.app.onAgentPrompt(sess, "Why are checkout pods crashlooping right now?")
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
	e.app.onAgentPrompt(sess2, "Drain gpu-worker-0 safely")
	assert.Equal(t, "drain gpu-worker-0 safely", sess2.Summary)
	e.app.onAgentTurnEnd(sess2, 0)
	select {
	case <-failDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for failed summary")
	}
	assert.Equal(t, "drain gpu-worker-0 safely", sess2.Summary)
	assert.Equal(t, flashesBefore, len(e.flashed()))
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
