// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/loop"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/remote"
	"github.com/fraser-isbester/bosun/internal/server"
	"github.com/fraser-isbester/bosun/internal/sessionlog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/test/bufconn"
)

func newRemoteWireEnv(t *testing.T, clusterName string) *wireEnv {
	t.Helper()
	cfg := mock.NewMockConfig(t)
	cfg.Bosun.Agent = &config.Agent{Provider: config.AgentProviderAnthropic, Model: "fake-model"}
	pump := &uiPump{ch: make(chan func(), 256)}
	a := NewApp(cfg)
	a.agentQueue = pump.post
	a.agentUI = pump.post
	require.NoError(t, a.Init("v0.0.0", 10))
	a.agentBody.SetRect(0, 0, 160, 40)

	e := &wireEnv{t: t, app: a, pump: pump}
	attachFakeCluster(t, e, clusterName)
	t.Cleanup(a.closeAgent)

	return e
}

func startRemoteAgentServer(t *testing.T, opener agent.Opener) (*server.Server, remote.Dialer) {
	t.Helper()
	store, err := sessionlog.NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: opener,
	})
	srv, err := server.New(server.Options{
		Sessions:      store,
		BuiltinRunner: runner,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = srv.Close() })

	lis := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() { _ = lis.Close() })
	go func() { _ = srv.Serve(lis) }()

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}

	return srv, dialer
}

func panelTranscriptText(p *agentPanel) string {
	if p == nil || p.tr == nil {
		return ""
	}
	var b strings.Builder
	for _, blk := range p.tr.blocks {
		b.WriteString(blk.e.Text)
		b.WriteByte('\n')
	}

	return b.String()
}

type remoteTestToolSet struct{}

func (*remoteTestToolSet) Specs() []agent.ToolSpec                { return nil }
func (*remoteTestToolSet) Describe(c agent.ToolCall) agent.Action { return agent.Action{Verb: c.Name} }
func (*remoteTestToolSet) Call(_ context.Context, c agent.ToolCall) agent.ToolResult {
	return agent.ToolResult{CallID: c.ID, Text: "unknown tool", IsError: true}
}

func TestAgentRemoteReattachHydration(t *testing.T) {
	replies := []string{
		"Checkout latency spikes are caused by DB pool exhaustion.",
		"Payments pod OOMKilled at 512Mi limit.",
	}
	var nextIdx int
	opener := func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		reply := replies[nextIdx%len(replies)]
		nextIdx++
		prov := agenttest.NewProvider(
			agenttest.TextStep(reply, 12, agent.StopEnd),
		)
		return loop.New(&loop.Options{
			Provider: prov,
			Tools:    &remoteTestToolSet{},
			Context:  d.WorkspaceContext,
		}), nil
	}

	_, dialer := startRemoteAgentServer(t, opener)

	// --- TUI #1: attach, create 2 tabs, send prompts, then detach (Ctrl-C) ---
	client1, err := remote.DialBufconn(dialer)
	require.NoError(t, err)

	e1 := newRemoteWireEnv(t, "remote-test")
	stop1 := e1.app.AttachRemote(client1, "default")

	// Tab 1: open agent panel (creates remote session #1) and send a prompt.
	e1.app.showAgent(true)
	require.Len(t, e1.app.agentSessions, 1)
	sess1 := e1.app.agentSessions[0]
	sess1ID := sess1.ID
	require.NotEmpty(t, sess1ID)

	sess1.Panel.submit("investigate checkout latency")
	pumpUntil(t, e1, "tab 1 assistant reply", func() bool {
		return !sess1.Panel.Busy() &&
			strings.Contains(panelTranscriptText(sess1.Panel), "DB pool exhaustion")
	})
	assert.Contains(t, sess1.Summary, "investigate checkout latency")

	// Tab 2: create a second agent tab and send a prompt.
	e1.app.newAgentSession()
	require.Len(t, e1.app.agentSessions, 2)
	sess2 := e1.app.agentSessions[1]
	sess2ID := sess2.ID
	require.NotEqual(t, sess1ID, sess2ID)

	sess2.Panel.submit("check payments oom")
	pumpUntil(t, e1, "tab 2 assistant reply", func() bool {
		return !sess2.Panel.Busy() &&
			strings.Contains(panelTranscriptText(sess2.Panel), "OOMKilled at 512Mi")
	})
	assert.Contains(t, sess2.Summary, "check payments oom")

	// Simulate Ctrl-C quitting TUI #1: closeAgent + detach remote streams.
	e1.app.closeAgent()
	stop1()
	require.NoError(t, client1.Close())

	// --- TUI #2: brand-new App attaches to the exact same server ---
	client2, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client2.Close() })

	e2 := newRemoteWireEnv(t, "remote-test")
	stop2 := e2.app.AttachRemote(client2, "default")
	t.Cleanup(stop2)

	// Assert TUI #2 immediately hydrates both agent tabs.
	pumpUntil(t, e2, "TUI #2 hydrates 2 agent tabs", func() bool {
		return len(e2.app.agentSessions) == 2
	})

	h1 := e2.app.findAgentSession(sess1ID)
	h2 := e2.app.findAgentSession(sess2ID)
	require.NotNil(t, h1, "expected session 1 to be hydrated")
	require.NotNil(t, h2, "expected session 2 to be hydrated")

	// Assert both tabs replay their full transcripts and summaries.
	pumpUntil(t, e2, "TUI #2 replays both transcripts and summaries", func() bool {
		t1 := panelTranscriptText(h1.Panel)
		t2 := panelTranscriptText(h2.Panel)
		return strings.Contains(t1, "investigate checkout latency") &&
			strings.Contains(t1, "DB pool exhaustion") &&
			strings.Contains(t2, "check payments oom") &&
			strings.Contains(t2, "OOMKilled at 512Mi") &&
			h1.Summary != "" && h2.Summary != ""
	})

	assert.Contains(t, h1.Summary, "investigate checkout latency")
	assert.Contains(t, h2.Summary, "check payments oom")

	// Opening the agent drawer on TUI #2 attaches to the first hydrated session
	// rather than creating a third tab.
	e2.app.showAgent(true)
	assert.Len(t, e2.app.agentSessions, 2)
	assert.Equal(t, sess1ID, e2.app.activeSessionID)
}

func TestAgentRemoteExplicitCloseDoesNotResurrect(t *testing.T) {
	opener := func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		prov := agenttest.NewProvider(
			agenttest.TextStep("All pods healthy.", 10, agent.StopEnd),
		)
		return loop.New(&loop.Options{
			Provider: prov,
			Tools:    &remoteTestToolSet{},
			Context:  d.WorkspaceContext,
		}), nil
	}

	_, dialer := startRemoteAgentServer(t, opener)

	// --- TUI #1: create 2 tabs, send prompt on tab 1, explicitly close tab 2 ---
	client1, err := remote.DialBufconn(dialer)
	require.NoError(t, err)

	e1 := newRemoteWireEnv(t, "remote-test")
	stop1 := e1.app.AttachRemote(client1, "default")

	e1.app.showAgent(true)
	require.Len(t, e1.app.agentSessions, 1)
	keepID := e1.app.agentSessions[0].ID

	e1.app.agentSessions[0].Panel.submit("check cluster health")
	pumpUntil(t, e1, "kept tab reply", func() bool {
		return !e1.app.agentSessions[0].Panel.Busy() &&
			strings.Contains(panelTranscriptText(e1.app.agentSessions[0].Panel), "All pods healthy.")
	})

	e1.app.newAgentSession()
	require.Len(t, e1.app.agentSessions, 2)
	closedID := e1.app.agentSessions[1].ID

	// Explicit Ctrl-W / closeAgentSession must close the session on bosun serve.
	require.NoError(t, e1.app.closeAgentSession(closedID))
	assert.Len(t, e1.app.agentSessions, 1)

	// Quit TUI #1.
	e1.app.closeAgent()
	stop1()
	require.NoError(t, client1.Close())

	// --- TUI #2: attach to the same server ---
	client2, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client2.Close() })

	e2 := newRemoteWireEnv(t, "remote-test")
	stop2 := e2.app.AttachRemote(client2, "default")
	t.Cleanup(stop2)

	pumpUntil(t, e2, "TUI #2 hydrates only kept tab", func() bool {
		return len(e2.app.agentSessions) == 1 &&
			strings.Contains(panelTranscriptText(e2.app.agentSessions[0].Panel), "All pods healthy.")
	})

	assert.Equal(t, keepID, e2.app.agentSessions[0].ID)
	assert.Nil(t, e2.app.findAgentSession(closedID), "explicitly closed tab must not resurrect on reattach")
}

func TestAgentRemoteSetModePersistsAcrossReattach(t *testing.T) {
	opener := func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		prov := agenttest.NewProvider(
			agenttest.TextStep("ready", 8, agent.StopEnd),
		)
		return loop.New(&loop.Options{
			Provider: prov,
			Tools:    &remoteTestToolSet{},
			Context:  d.WorkspaceContext,
		}), nil
	}

	_, dialer := startRemoteAgentServer(t, opener)

	client1, err := remote.DialBufconn(dialer)
	require.NoError(t, err)

	e1 := newRemoteWireEnv(t, "remote-test")
	stop1 := e1.app.AttachRemote(client1, "default")

	e1.app.showAgent(true)
	require.Len(t, e1.app.agentSessions, 1)
	sessID := e1.app.agentSessions[0].ID

	require.NoError(t, e1.app.agentSessions[0].Conv.SetMode(agent.ModeDanger))
	assert.Equal(t, agent.ModeDanger, e1.app.agentSessions[0].Conv.Info().Mode)

	e1.app.closeAgent()
	stop1()
	require.NoError(t, client1.Close())

	// Reattach TUI #2 and verify persisted mode.
	client2, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client2.Close() })

	e2 := newRemoteWireEnv(t, "remote-test")
	stop2 := e2.app.AttachRemote(client2, "default")
	t.Cleanup(stop2)

	pumpUntil(t, e2, "TUI #2 hydrates session with ModeDanger", func() bool {
		s := e2.app.findAgentSession(sessID)
		return s != nil && s.Conv.Info().Mode == agent.ModeDanger
	})
}
