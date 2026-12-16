// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"strings"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testSlash = []slashSpec{
	{"new", "", "start a new conversation"},
	{"model", "[id]", "pick a model"},
	{"mode", "[safety|auto|danger]", "set the mode"},
	{"use", "[provider]", "pick a provider"},
}

func slashNames(ss []slashSpec) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.name)
	}

	return out
}

func TestSlashHints(t *testing.T) {
	uu := map[string]struct {
		text       string
		want       []string
		completing bool
	}{
		"slash":         {"/", []string{"new", "model", "mode", "use"}, true},
		"prefix":        {"/mo", []string{"model", "mode"}, true},
		"upper":         {"/MO", []string{"model", "mode"}, true},
		"exact-first":   {"/mode", []string{"mode", "model"}, true},
		"no-match":      {"/zz", nil, false},
		"argument":      {"/model gpt", []string{"model"}, false},
		"argument-case": {"/Model ", []string{"model"}, false},
		"no-argument":   {"/new now", nil, false},
		"partial-space": {"/mo x", nil, false},
		"message":       {"/etc/hosts is broken", nil, false},
		"tab":           {"/mo\tx", nil, false},
		"lines":         {"/mo\n", nil, false},
		"plain":         {"hello", nil, false},
		"empty":         {"", nil, false},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			mm, completing := slashHints(testSlash, u.text)
			if u.want == nil {
				assert.Empty(t, mm)
			} else {
				assert.Equal(t, u.want, slashNames(mm))
			}
			assert.Equal(t, u.completing, completing)
		})
	}
}

func TestSlashSpecForms(t *testing.T) {
	assert.Equal(t, "/new", testSlash[0].form())
	assert.Equal(t, "/new", testSlash[0].completion())
	assert.Equal(t, "/model [id]", testSlash[1].form())
	assert.Equal(t, "/model ", testSlash[1].completion(), "a space, so the argument can follow")
}

// The hints are read off the same table the dispatcher runs, so every command
// must be complete there.
func TestAgentSlashTable(t *testing.T) {
	cc := agentSlashCmds()
	require.NotEmpty(t, cc)
	seen := map[string]bool{}
	for _, c := range cc {
		assert.NotNil(t, c.run, c.name)
		assert.NotEmpty(t, c.desc, c.name)
		assert.Equal(t, strings.ToLower(c.name), c.name, "the dispatcher lowercases what is typed")
		assert.NotContains(t, c.name, " ")
		assert.False(t, seen[c.name], "%s twice", c.name)
		seen[c.name] = true
		assert.Contains(t, agentSlashUsage(), c.form())
	}
	assert.Len(t, agentSlashSpecs(), len(cc))
	for _, want := range []string{"/model [id]", "/use [provider]", "/trust <ctx>", "/prom <query>"} {
		assert.Contains(t, agentSlashUsage(), want)
	}
}

func newSlashInput(t *testing.T) *inputEnv {
	t.Helper()
	e := newInputEnv(t)
	e.in.slash = testSlash

	return e
}

func TestInputTabCompletesASlashCommand(t *testing.T) {
	e := newSlashInput(t)
	e.typ("/mo")
	e.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "/model ", e.in.Text(), "the first match, then room for the argument")

	e.in.Clear()
	e.typ("/ne")
	e.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "/new", e.in.Text(), "no space when there is no argument")

	e.in.Clear()
	e.typ("/n")
	e.key(tcell.KeyRight, tcell.ModNone)
	assert.Equal(t, "/new", e.in.Text(), "Right at the end accepts, as in the command prompt")

	e.in.Clear()
	e.typ("/n")
	e.key(tcell.KeyCtrlF, tcell.ModNone)
	assert.Equal(t, "/new", e.in.Text())
}

func TestInputCyclesTheSlashHints(t *testing.T) {
	e := newSlashInput(t)
	e.typ("/mo")
	e.key(tcell.KeyDown, tcell.ModNone)
	e.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "/mode ", e.in.Text())

	e.in.Clear()
	e.typ("/")
	e.key(tcell.KeyUp, tcell.ModNone)
	mm, sel, _ := e.in.hints()
	assert.Equal(t, "use", mm[sel].name, "Up from the first wraps to the last")

	e.typ("m")
	_, sel, _ = e.in.hints()
	assert.Zero(t, sel, "typing starts the selection over")
}

func TestInputTabStillIndentsOutsideASlashCommand(t *testing.T) {
	e := newSlashInput(t)
	e.typ("hi")
	e.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "hi    ", e.in.Text())

	e.in.Clear()
	e.typ("/zz")
	e.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "/zz    ", e.in.Text())

	plain := newInputEnv(t)
	plain.typ("/mo")
	plain.key(tcell.KeyTab, tcell.ModNone)
	assert.Equal(t, "/mo    ", plain.in.Text(), "no commands, no completion")
}

func TestInputHistoryIsNotTrappedByASlashCommand(t *testing.T) {
	e := newSlashInput(t)
	for _, s := range []string{"first", "/new", "/model"} {
		e.in.Remember(s)
	}
	e.key(tcell.KeyUp, tcell.ModNone)
	assert.Equal(t, "/model", e.in.Text())
	e.key(tcell.KeyUp, tcell.ModNone)
	assert.Equal(t, "/new", e.in.Text())
	e.key(tcell.KeyUp, tcell.ModNone)
	assert.Equal(t, "first", e.in.Text())
	e.key(tcell.KeyDown, tcell.ModNone)
	e.key(tcell.KeyDown, tcell.ModNone)
	assert.Equal(t, "/model", e.in.Text())
}

func TestInputEnterSendsWhatWasTypedNotTheHint(t *testing.T) {
	e := newSlashInput(t)
	e.typ("/mo")
	e.key(tcell.KeyEnter, tcell.ModNone)
	assert.Equal(t, []string{"/mo"}, e.sent)
}

func TestInputHintsNothingWhileDisabled(t *testing.T) {
	e := newSlashInput(t)
	e.typ("/mo")
	e.in.disabled = true
	mm, _, _ := e.in.hints()
	assert.Empty(t, mm)
}

func TestPanelShowsSlashHints(t *testing.T) {
	e := newPanelEnv(t, func(h *agentHost) {
		h.slash = func(string) bool { return true }
		h.slashCmds = testSlash
	})
	e.typ("/mo")
	s := joined(e.screen(80, 20))
	assert.Contains(t, s, "/model [id]")
	assert.Contains(t, s, "pick a model")
	assert.Contains(t, s, "/mode [safety|auto|danger]")
	assert.Contains(t, s, "set the mode")
	assert.NotContains(t, s, "/new")
	assert.Contains(t, s, "/model", "the rest of the selected command trails the cursor")

	e.key(tcell.KeyTab)
	assert.Equal(t, "/model ", e.p.in.Text())
	s = joined(e.screen(80, 20))
	assert.Contains(t, s, "/model [id]", "the argument form stays while it is typed")
	assert.NotContains(t, s, "/mode [")

	e.typ("x")
	e.key(tcell.KeyBackspace2)
	e.key(tcell.KeyCtrlU)
	assert.NotContains(t, joined(e.screen(80, 20)), "/model [id]", "nothing typed, nothing hinted")

	e.typ("/")
	for _, h := range []int{1, 2, 3, 4} {
		assert.NotPanics(t, func() { e.screen(80, h) }, "height %d", h)
	}
}

func TestPanelScrollsTheSlashHintsToTheSelection(t *testing.T) {
	var many []slashSpec
	for _, n := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"} {
		many = append(many, slashSpec{n, "", "does " + n})
	}
	e := newPanelEnv(t, func(h *agentHost) {
		h.slash = func(string) bool { return true }
		h.slashCmds = many
	})
	e.typ("/a")
	s := joined(e.screen(80, 30))
	assert.Contains(t, s, "does a6")
	assert.NotContains(t, s, "does a7", "at most slashHintRows rows")
	e.key(tcell.KeyUp)
	s = joined(e.screen(80, 30))
	assert.Contains(t, s, "does a8", "the selection is kept in sight")
	assert.NotContains(t, s, "does a1")
}

func TestPanelWithoutSlashCommandsHintsNothing(t *testing.T) {
	e := newPanelEnv(t, func(h *agentHost) { h.slashCmds = testSlash })
	e.typ("/mo")
	assert.NotContains(t, joined(e.screen(80, 20)), "pick a model", "no dispatcher, no hints")
}

func TestAgentPanelHintsTheDispatcherTable(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.push("pods")
	e.size(160, 40)
	e.ctrlX()
	require.NotNil(t, e.app.agentPanel)
	assert.Equal(t, agentSlashSpecs(), e.app.agentPanel.in.slash)

	for _, r := range "/hel" {
		e.app.agentPanel.InputHandler()(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone), nil)
	}
	e.panelKey(tcell.KeyTab)
	assert.Equal(t, "/help", e.app.agentPanel.in.Text())
	e.app.agentPanel.in.last = time.Time{} // keys this close together read as a paste
	before := len(e.flashed())
	e.panelKey(tcell.KeyEnter)
	assert.Len(t, e.flashed(), before, "help is not a toast")
	assert.Empty(t, e.conv.Submitted(), "nor a message to the model")
	for _, w := range []int{100, narrowMinCols} {
		out := joined(drawLines(t, e.app.agentPanel, w, 40))
		assert.Contains(t, out, "Slash commands:")
		assert.Contains(t, out, "/model [id] — pick a model", "each command with what it does")
		assert.Contains(t, out, "/help — list the slash commands")
	}
}

func TestAnUnknownSlashCommandPointsAtHelp(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.ctrlX()
	assert.True(t, e.app.agentSlashCmd("/nope"))
	ff := e.flashed()
	require.NotEmpty(t, ff)
	assert.Contains(t, ff[len(ff)-1], "/help")
	assert.NotContains(t, ff[len(ff)-1], "/model", "not the whole list in a toast")
}
