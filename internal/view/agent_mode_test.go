// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/discover"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// modeEnv is an app whose every session has a conversation of its own.
type modeEnv struct {
	*wireEnv
	convs []*agenttest.Conversation
	deps  []agent.Deps
	err   error
}

func newModeEnv(t *testing.T) *modeEnv {
	t.Helper()
	m := &modeEnv{wireEnv: newWireEnv(t, true)}
	m.app.SetAgentOpener(func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		c := agenttest.NewConversation(testInfo())
		c.ModeErr = m.err
		m.convs, m.deps = append(m.convs, c), append(m.deps, d)
		return c, nil
	})
	m.push("pods")
	m.size(160, 40)

	return m
}

func (m *modeEnv) modes() []string {
	var out []string
	for _, c := range m.convs {
		out = append(out, c.Info().Mode.String())
	}

	return out
}

func (m *modeEnv) lastFlash() string {
	ff := m.flashed()
	if len(ff) == 0 {
		return ""
	}

	return ff[len(ff)-1]
}

// status is the line above the input, as drawn w columns wide.
func (m *modeEnv) status(w int) string {
	p := m.app.agentPanel
	p.info = p.conv.Info()
	ll := drawLines(m.t, p, w, 12)
	require.GreaterOrEqual(m.t, len(ll), 4)

	return ll[len(ll)-3]
}

func TestShiftTabCyclesTheModes(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	assert.Equal(t, []string{"safety"}, m.modes(), "the mode at startup")
	assert.Contains(t, m.status(80), " safety ──")

	m.panelKey(tcell.KeyBacktab)
	assert.Equal(t, []string{"auto"}, m.modes())
	assert.Contains(t, m.status(80), " auto ──")
	assert.Contains(t, m.lastFlash(), "gatekeeper")

	m.panelKey(tcell.KeyBacktab)
	assert.Equal(t, []string{"danger"}, m.modes())
	assert.Contains(t, m.status(80), " danger ──")
	_, st := m.app.agentPanel.modeTag()
	fg, _, attr := st.Decompose()
	assert.Equal(t, m.app.Styles.Frame().Status.ErrorColor.Color(), fg, "it looks like a warning")
	assert.NotZero(t, attr&tcell.AttrBold)
	assert.Contains(t, m.lastFlash(), "deletes included")
	hd := m.app.headerData()
	assert.Equal(t, "danger", hd.AgentMode, "the header names it, panel hidden or not")
	assert.True(t, hd.AgentDanger)
	assert.Contains(t, m.status(16), "danger", "a narrow panel keeps the mode")
	assert.NotContains(t, m.app.agentPanel.title(), "danger", "named once, by the input")

	m.panelKey(tcell.KeyBacktab)
	assert.Equal(t, []string{"safety"}, m.modes())
	assert.Empty(t, m.app.headerData().AgentMode, "the default mode is not named in the header")
}

func TestTheOldNameOfDangerModeStillWorks(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	assert.True(t, m.app.agentSlashCmd("/mode skip"))
	assert.Equal(t, []string{"danger"}, m.modes())
}

func TestModeCommands(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	slash := func(s string) func() { return func() { assert.True(t, m.app.agentSlashCmd(s)) } }
	colon := func(s string) func() { return func() { m.app.agentCmd(cmd.NewInterpreter(s)) } }
	for _, u := range []struct {
		run   func()
		want  string
		flash string
	}{
		{slash("/mode auto"), "auto", "auto"},
		{slash("/mode"), "auto", "mode is auto"},
		{colon("agent mode danger"), "danger", "danger"},
		{colon("agent mode"), "danger", "mode is danger"},
		{slash("/mode yolo"), "danger", "usage: /mode"},
		{colon("agent mode yolo"), "danger", "usage: "},
		{slash("/auto"), "auto", ""},
		{slash("/auto"), "safety", ""},
		{colon("agent auto on"), "auto", ""},
		{colon("agent auto off"), "safety", ""},
		{slash("/auto on"), "auto", ""},
		{slash("/mode safety"), "safety", ""},
	} {
		u.run()
		assert.Equal(t, u.want, m.convs[0].Info().Mode.String())
		assert.Contains(t, m.lastFlash(), u.flash)
	}
	assert.Contains(t, panelTranscriptText(m.app.agentPanel), "Mode: auto")
	assert.Contains(t, panelTranscriptText(m.app.agentPanel), "Mode: danger")
}

func TestAModeHoldsForEverySession(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	m.panelKey(tcell.KeyBacktab)
	m.panelKey(tcell.KeyBacktab)
	m.app.agentSlashCmd("/new")
	assert.Equal(t, []string{"danger", "danger"}, m.modes(), "kept for the next conversation")

	m.panelKey(tcell.KeyBacktab)
	assert.Equal(t, []string{"safety", "safety"}, m.modes(), "no hidden session is left in danger")
}

func TestModesNeedWrites(t *testing.T) {
	m := newModeEnv(t)
	m.err = errors.New("writes are disabled")
	m.ctrlX()
	m.panelKey(tcell.KeyBacktab)
	assert.Contains(t, m.lastFlash(), "writes are disabled")
	assert.Equal(t, agent.ModeSafety, m.app.agentMode)
	assert.Equal(t, []string{"safety"}, m.modes())
}

// What a watch says is not what the user says.
func TestAWatchDoesNotSpeakForTheUser(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	m.app.agentPanel.queueTriage("-- fired --", `Watch "delete prod" fired`)
	assert.Empty(t, m.convs[0].Submitted())
	assert.Equal(t, []string{`Watch "delete prod" fired`}, m.convs[0].SubmittedEvents())
}

func TestTheHostOffersALightModel(t *testing.T) {
	for name, u := range map[string]struct{ listed, want string }{
		"found":          {`{"data":[{"id":"claude-opus-5-5"},{"id":"claude-haiku-5-5"}]}`, "claude-haiku-5-5"},
		"no-light-one":   {`{"data":[{"id":"claude-opus-5-5"}]}`, ""},
		"unknown-family": {`{"data":[{"id":"in-house-7b"}]}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(u.listed)) }))
			defer srv.Close()
			m := newModeEnv(t)
			m.app.agentCatalog = discover.NewCatalog(&discover.Env{
				HTTP:  srv.Client(),
				Key:   func(context.Context, *config.Agent) (string, error) { return "k", nil },
				Check: func(context.Context, *config.Agent) error { return nil },
			})
			m.ctrlX()
			require.Len(t, m.deps, 1)
			require.NotNil(t, m.deps[0].LightModel, "the host passes one on")
			got, err := m.app.agentLightModel(&config.Agent{Provider: config.AgentProviderAnthropic, Model: "x", BaseURL: srv.URL})(context.Background())
			require.NoError(t, err, "having none is an answer, not a failure to retry")
			assert.Equal(t, u.want, got)
		})
	}
}

func TestASetIsApprovedInTheDialog(t *testing.T) {
	m := newModeEnv(t)
	m.ctrlX()
	ap := &agent.Approval{
		Tool:    "apply_changes",
		Action:  agent.Action{Verb: "delete", Object: "2 changes", Clusters: []string{"prod-use1", "prod-euw1"}, Mutating: true},
		Summary: "2 changes on 2 clusters: 2 delete",
		Detail:  "prod-use1: 1 change\n  1. delete deployment mon/prom",
		Reason:  "they said [red]staging",
	}
	got := askAsync(m.app, context.Background(), ap)
	m.pump.run(t)
	require.True(t, m.app.Main.IsTopDialog())
	assert.Nil(t, m.app.agentPanel.pendingApproval)
	out := drawnDialog(t, m.app)
	for _, want := range []string{"prod-use1, prod-euw1", "2 changes on 2 clusters", "1. delete deployment mon/prom", "gatekeeper: they said [red]staging", "Approve once"} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "this session", "nothing to trust")
	m.dialogKey(tcell.KeyEscape)
	assert.Equal(t, agent.Deny, <-got)
}

func drawnDialog(t *testing.T, a *App) string {
	t.Helper()
	d := a.Main.GetPrimitive("agent-approval")
	require.NotNil(t, d)

	return joined(drawLines(t, d, 110, 30))
}
