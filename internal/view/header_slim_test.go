// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"strings"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSlimApp(t *testing.T, headless, oneLine bool) (*App, *tview.Flex) {
	t.Helper()
	a := NewApp(mock.NewMockConfig(t))
	a.Config.Bosun.UI.Headless = headless
	a.Config.Bosun.UI.OneLine = oneLine
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.layout(ctx)

	return a, a.Main.GetPrimitive("main").(*tview.Flex)
}

func itemHeight(t *testing.T, main *tview.Flex, p tview.Primitive) int {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(120, 30)
	main.SetRect(0, 0, 120, 30)
	main.Draw(screen)
	_, _, _, h := p.GetRect()

	return h
}

func TestHeadlessShowsTheThreeLines(t *testing.T) {
	a, main := newSlimApp(t, true, false)
	assert.Same(t, a.slimHeader(), main.ItemAt(0))
	assert.Equal(t, ui.HeaderLines, itemHeight(t, main, main.ItemAt(0)))
}

func TestOneLineKeepsTheBridgeBar(t *testing.T) {
	a, main := newSlimApp(t, true, true)
	assert.Same(t, a.statusIndicator(), main.ItemAt(0))
	assert.Equal(t, 1, itemHeight(t, main, main.ItemAt(0)))
}

func TestNotHeadlessStartsFull(t *testing.T) {
	a, main := newSlimApp(t, false, false)
	assert.Same(t, a.header, main.ItemAt(0))
	assert.Equal(t, ui.LogoArtHeight+1, itemHeight(t, main, main.ItemAt(0)))
}

func TestToggleSwitchesBetweenFullAndTheCompactForm(t *testing.T) {
	for name, oneLine := range map[string]bool{"three lines": false, "one line": true} {
		t.Run(name, func(t *testing.T) {
			a, main := newSlimApp(t, true, oneLine)
			compact := main.ItemAt(0)
			a.toggleHeader(true, true)
			assert.Same(t, a.header, main.ItemAt(0))
			a.toggleHeader(false, true)
			assert.Same(t, compact, main.ItemAt(0))
			a.toggleHeader(false, true)
			assert.Same(t, compact, main.ItemAt(0), "toggling twice to the same form leaves one header")
			n := 0
			for main.ItemAt(n) != nil {
				n++
			}
			assert.Equal(t, 4, n, "header, body, crumbs, flash")
		})
	}
}

// The crumbs are found where they are, not at a fixed place: the prompt takes
// the second place while it is up.
func TestCrumbsToggleWithThePromptUp(t *testing.T) {
	a, main := newSlimApp(t, true, false)
	main.AddItemAtIndex(1, a.Prompt(), 3, 1, false)
	a.toggleCrumbs(false)
	for i := 0; main.ItemAt(i) != nil; i++ {
		assert.NotSame(t, a.Crumbs(), main.ItemAt(i), "crumbs are gone")
	}
	assert.Same(t, a.Prompt(), main.ItemAt(1), "the prompt is where it was")
	a.toggleCrumbs(true)
	crumbs := -1
	for i := 0; main.ItemAt(i) != nil; i++ {
		if main.ItemAt(i) == a.Crumbs() {
			crumbs = i
		}
	}
	assert.Equal(t, 3, crumbs, "after header, prompt and body")
}

// screenText draws main and reads all of its cells back.
func screenText(t *testing.T, main *tview.Flex, width int) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, screen.Init())
	defer screen.Fini()
	screen.SetSize(width, 30)
	main.SetRect(0, 0, width, 30)
	main.Draw(screen)
	var b strings.Builder
	for y := range 30 {
		for x := range width {
			r, _, _, _ := screen.GetContent(x, y)
			b.WriteRune(r)
		}
		b.WriteByte('\n')
	}

	return b.String()
}

// Transient messages are seen whichever header there is.
func TestStatusMessagesShowInEveryForm(t *testing.T) {
	for name, tc := range map[string]struct {
		headless, oneLine bool
	}{"three lines": {true, false}, "one line": {true, true}, "full": {false, false}} {
		t.Run(name, func(t *testing.T) {
			a, main := newSlimApp(t, tc.headless, tc.oneLine)
			for _, l := range []model.FlashLevel{model.FlashInfo, model.FlashWarn, model.FlashErr} {
				a.showStatus(l, "Dial [red]K8s Toast")
				assert.Contains(t, screenText(t, main, 120), "Dial [red]K8s Toast", "level %v", l)
			}
		})
	}
}

func TestSlimHeaderDataFollowsTheApp(t *testing.T) {
	a, _ := newSlimApp(t, true, false)
	d := a.headerData()
	assert.Equal(t, a.Config.ActiveContextName(), d.Context)
	assert.Equal(t, ui.AccessRW, d.Access)
	assert.False(t, d.AskAgent, "no agent, no ask")
	assert.Equal(t, ui.AgentNone, d.Agent)

	a.Config.Bosun.ReadOnly = true
	assert.Equal(t, ui.AccessRO, a.headerData().Access)
}

func TestHeaderAccessIsPerContext(t *testing.T) {
	a, _ := newSlimApp(t, true, false)
	m := &model.ClusterMeta{Fleet: &model.FleetMeta{Members: []model.FleetMember{{Name: "a"}, {Name: "b"}}}}
	assert.Equal(t, ui.AccessRW, a.headerAccess(m))
	a.Config.Bosun.ReadOnly = true
	assert.Equal(t, ui.AccessRO, a.headerAccess(m), "all read-only")
	assert.Equal(t, ui.AccessRO, a.headerAccess(nil))
}

func TestContextsKeyIsFreeAndInHelp(t *testing.T) {
	a, _ := newSlimApp(t, true, false)
	a.bindKeys()
	k, ok := a.HasAction(ui.AsKey(tcell.NewEventKey(contextsKey, 0, tcell.ModNone)))
	require.True(t, ok)
	assert.True(t, k.Opts.Shared)

	for _, taken := range []tcell.Key{tcell.KeyCtrlH, tcell.KeyCtrlI, tcell.KeyCtrlJ, tcell.KeyCtrlM} {
		assert.NotEqual(t, contextsKey, taken, "aliases of terminal keys")
	}
	var found bool
	for _, h := range (&Help{}).showGeneral() {
		found = found || (strings.EqualFold(h.Mnemonic, "ctrl-v") && strings.Contains(strings.ToLower(h.Description), "unreachable"))
	}
	assert.True(t, found, "the key is in the help")
}

func TestHeaderAgentIsNotShownWithoutOne(t *testing.T) {
	e := newWireEnv(t, false)
	d := e.app.headerData()
	assert.False(t, d.AskAgent)
	assert.Equal(t, ui.AgentNone, d.Agent)
}

func TestHeaderAgentIdleWorkingAndNeedingApproval(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)
	d := e.app.headerData()
	assert.True(t, d.AskAgent)
	assert.Equal(t, ui.AgentIdle, d.Agent, "no panel yet: idle")

	e.ctrlX()
	assert.Equal(t, ui.AgentIdle, e.app.headerData().Agent)
	e.app.agentPanel.submit("go")
	require.True(t, e.app.agentPanel.Busy())
	assert.Equal(t, ui.AgentWorking, e.app.headerData().Agent)

	// Needing approval comes before working, in a dialog or in the panel.
	got := askAsync(e.app, context.Background(), scaleApproval(true))
	e.pump.run(t)
	assert.Equal(t, ui.AgentApproval, e.app.headerData().Agent)
	e.dialogKey(tcell.KeyEscape)
	<-got
	assert.Equal(t, ui.AgentWorking, e.app.headerData().Agent, "answered: the turn goes on")
}

// While the agent has the keyboard the header shows the keys the menu pins.
func TestHeaderKeysAreTheAgentsWhileItHasTheKeyboard(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)
	assert.Empty(t, e.app.headerKeys(), "the view's only hint is not shown in its menu")
	e.ctrlX()
	require.True(t, e.app.agentFocused())
	got := e.app.headerKeys()
	assert.Equal(t, ui.HintKeys(e.app.agentPanel.Hints()), got)
	require.NotEmpty(t, got)
	assert.Equal(t, "<enter>", got[0].Key)
}

// The three lines on the real layout: the body is below them, and the keys are
// those of the view on top, in a fleet of clusters.
func TestSlimHeaderOnTheLayoutWithAFleet(t *testing.T) {
	e := newFleetApp(t, true, "alpha", "beta", "gamma")
	e.dial(t)
	a := e.app
	a.Config.Bosun.UI.Headless = true
	a.Config.Bosun.UI.OneLine = false
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.layout(ctx)
	main := a.Main.GetPrimitive("main").(*tview.Flex)

	pods := NewPod(client.PodGVR)
	require.NoError(t, a.inject(pods, true))
	browserOf(t, pods).refreshActions()
	a.clusterModel.SetFleetSource(a.headerFleetView)
	a.clusterModel.AddListener(a.slimHeader())
	a.clusterModel.Refresh()

	for _, w := range []int{80, 120, 200} {
		txt := strings.Split(screenText(t, main, w), "\n")
		for i := range 3 {
			assert.LessOrEqual(t, len([]rune(strings.TrimRight(txt[i], " "))), w)
		}
		t.Logf("width %d\n%s\n%s\n%s", w, txt[0], txt[1], txt[2])
		assert.Contains(t, txt[0], "[RW]")
		assert.Contains(t, txt[1], "3/3 reachable")
		assert.Contains(t, txt[2], "<l> logs")
		assert.Contains(t, txt[2], "<ctrl-e> more")
		assert.NotContains(t, txt[2], "<ctrl-y>", "no agent in this app: nothing to ask")
	}

	a.Config.Bosun.ReadOnly = true
	a.clusterModel.Refresh()
	txt := strings.Split(screenText(t, main, 200), "\n")
	assert.Contains(t, txt[0], "[RO]")
	assert.NotContains(t, txt[2], "<e> edit")
}
