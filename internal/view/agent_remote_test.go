// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/agenttest"
	"github.com/fraser-isbester/scry/internal/agent/discover"
	"github.com/fraser-isbester/scry/internal/agent/loop"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/config/mock"
	"github.com/fraser-isbester/scry/internal/model"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func newRemoteWireEnv(t *testing.T, clusterName string) *wireEnv {
	t.Helper()
	cfg := mock.NewMockConfig(t)
	cfg.Scry.Agent = &config.Agent{Provider: config.AgentProviderAnthropic, Model: "fake-model"}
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

func startRemoteAgentServer(t *testing.T, opener agent.Opener) remote.Dialer {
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

	return dialer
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

	dialer := startRemoteAgentServer(t, opener)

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

	dialer := startRemoteAgentServer(t, opener)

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

	// Explicit Ctrl-W / closeAgentSession must close the session on scry serve.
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

	dialer := startRemoteAgentServer(t, opener)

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
	assert.Equal(t, agent.ModeDanger, e2.app.agentMode, "App.agentMode must sync on hydrate")
}

// fakeAgentServiceClient is a lightweight test double for AgentServiceClient.
type fakeAgentServiceClient struct {
	scryv1.AgentServiceClient

	mu                 sync.Mutex
	sendPromptReqs     []*scryv1.SendPromptRequest
	setAutoApproveReqs []*scryv1.SetAutoApproveRequest
	markReadIDs        []string
	resolveErr         error
	stopResp           *scryv1.StopTurnResponse
	stopErr            error
	watches            []*scryv1.WatchInfo
	canceledWatches    []string
}

func (f *fakeAgentServiceClient) SendPrompt(_ context.Context, in *scryv1.SendPromptRequest, _ ...grpc.CallOption) (*scryv1.SendPromptResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendPromptReqs = append(f.sendPromptReqs, in)
	return &scryv1.SendPromptResponse{}, nil
}

func (f *fakeAgentServiceClient) StopTurn(_ context.Context, _ *scryv1.StopTurnRequest, _ ...grpc.CallOption) (*scryv1.StopTurnResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopErr != nil {
		return nil, f.stopErr
	}
	if f.stopResp != nil {
		return f.stopResp, nil
	}
	return &scryv1.StopTurnResponse{Stopped: false}, nil
}

func (f *fakeAgentServiceClient) ResolveApproval(_ context.Context, _ *scryv1.ResolveApprovalRequest, _ ...grpc.CallOption) (*scryv1.ResolveApprovalResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return &scryv1.ResolveApprovalResponse{}, nil
}

func (f *fakeAgentServiceClient) SetAutoApprove(_ context.Context, in *scryv1.SetAutoApproveRequest, _ ...grpc.CallOption) (*scryv1.SetAutoApproveResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setAutoApproveReqs = append(f.setAutoApproveReqs, in)
	var approved []string
	if in.GetApproved() {
		approved = []string{in.GetCluster()}
	}
	return &scryv1.SetAutoApproveResponse{
		Session: &scryv1.SessionSnapshot{
			SessionId:     in.GetSessionId(),
			WritesEnabled: true,
			Provider:      "anthropic",
			AutoApproved:  approved,
		},
	}, nil
}

func (f *fakeAgentServiceClient) MarkRead(_ context.Context, in *scryv1.MarkReadRequest, _ ...grpc.CallOption) (*scryv1.MarkReadResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.markReadIDs = append(f.markReadIDs, in.GetSessionId())
	return &scryv1.MarkReadResponse{}, nil
}

func (f *fakeAgentServiceClient) ListWatches(_ context.Context, _ *scryv1.ListWatchesRequest, _ ...grpc.CallOption) (*scryv1.ListWatchesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &scryv1.ListWatchesResponse{Watches: f.watches}, nil
}

func (f *fakeAgentServiceClient) CancelWatch(_ context.Context, in *scryv1.CancelWatchRequest, _ ...grpc.CallOption) (*scryv1.CancelWatchResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, w := range f.watches {
		if w.GetId() == in.GetWatchId() {
			f.watches = append(f.watches[:i], f.watches[i+1:]...)
			f.canceledWatches = append(f.canceledWatches, in.GetWatchId())
			return &scryv1.CancelWatchResponse{Canceled: true}, nil
		}
	}
	return &scryv1.CancelWatchResponse{Canceled: false}, nil
}

func TestAgentRemoteMultiTabApprovalsAndStructuredFields(t *testing.T) {
	fake := &fakeAgentServiceClient{}
	e := newRemoteWireEnv(t, "prod-us")

	// Build two remote sessions without opening the drawer (simulating startup reattach).
	conv1 := newRemoteConversation(context.Background(), fake, "default", &scryv1.SessionSnapshot{
		SessionId:     "sess-1",
		WritesEnabled: true,
		Provider:      "anthropic",
	})
	p1 := newAgentPanel(e.app.newAgentHost(), conv1)
	s1 := &agentSession{ID: "sess-1", Conv: conv1, Panel: p1, remote: true}

	conv2 := newRemoteConversation(context.Background(), fake, "default", &scryv1.SessionSnapshot{
		SessionId:     "sess-2",
		WritesEnabled: true,
		Provider:      "anthropic",
	})
	p2 := newAgentPanel(e.app.newAgentHost(), conv2)
	s2 := &agentSession{ID: "sess-2", Conv: conv2, Panel: p2, remote: true}

	e.app.agentSessions = []*agentSession{s1, s2}
	e.app.activeSessionID = s1.ID
	e.app.agentPanel = s1.Panel
	e.app.agentBody.panel = s1.Panel
	e.app.agentBody.shown = false

	// Approval arriving on background tab s2 while drawer is closed must attach
	// to s2.Panel (not s1.Panel) and must NOT pop a global modal over startup.
	e.app.handleRemoteApproval(s2, &scryv1.PendingApproval{
		ApprovalId: "ap-2",
		Tool:       "scale_deployment",
		Verb:       "scale",
		Object:     "deployment/api -> 5",
		Summary:    "Scale api to 5 replicas",
		Reason:     "high-impact production scaling",
		Diff:       "- replicas: 2\n+ replicas: 5",
		Clusters:   []string{"prod-us"},
		CanTrust:   true,
	})

	assert.Nil(t, s1.Panel.pendingApproval, "active tab must not receive background tab's approval")
	require.NotNil(t, s2.Panel.pendingApproval, "owning tab must hold the pending approval")
	assert.Equal(t, "scale", s2.Panel.pendingApproval.ap.Action.Verb)
	assert.Equal(t, "deployment/api -> 5", s2.Panel.pendingApproval.ap.Action.Object)
	assert.Equal(t, "high-impact production scaling", s2.Panel.pendingApproval.ap.Reason)
	assert.Empty(t, e.app.approvalModalSessionID, "closed drawer must not pop a global modal over startup")

	// Tab rail marks only tab 2 as tabStateNeedsYou.
	tabs := e.app.agentTabs()
	require.Len(t, tabs, 2)
	assert.Equal(t, tabStateIdle, tabs[0].State)
	assert.Equal(t, tabStateNeedsYou, tabs[1].State)

	// The banner tells less than there is to approve: it leads to the dialog.
	require.True(t, e.app.switchAgentSession("sess-2"))
	for _, k := range []rune{'a', 'y'} {
		assert.Equal(t, k == 'y', s2.Panel.approvalKey(tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)))
		assert.NotNil(t, s2.Panel.pendingApproval, "not approved unseen")
	}
	assert.Equal(t, "sess-2", e.app.approvalModalSessionID, "the dialog shows")

	// Clearing s2's approval must not touch s1.
	e.app.clearRemoteApproval(s2, "ap-2")
	assert.Nil(t, s2.Panel.pendingApproval)
	assert.Empty(t, s2.pendingApprovalID)
}

func TestAgentRemoteTranscriptDedupeNoticeCloseReplayAndStopReconcile(t *testing.T) {
	fake := &fakeAgentServiceClient{
		stopResp: &scryv1.StopTurnResponse{Stopped: false},
	}
	conv := newRemoteConversation(context.Background(), fake, "default", &scryv1.SessionSnapshot{
		SessionId:     "sess-dedupe",
		Model:         "claude-4",
		Provider:      "anthropic",
		WritesEnabled: false,
		AutoApproved:  []string{"staging"},
		LastSeq:       5,
	})

	// Info() reflects Snapshot fields accurately.
	info := conv.Info()
	assert.False(t, info.WritesEnabled)
	assert.Equal(t, "anthropic", info.Provider)
	assert.Equal(t, []string{"staging"}, info.AutoApproved)

	// SubmitEvent sends IsEvent: true; Submit sends IsEvent: false.
	require.NoError(t, conv.SubmitEvent("watch fired: pod crashed"))
	conv.mu.Lock()
	conv.busy = false
	conv.mu.Unlock()
	require.NoError(t, conv.Submit("manual user prompt"))

	fake.mu.Lock()
	require.Len(t, fake.sendPromptReqs, 2)
	assert.True(t, fake.sendPromptReqs[0].GetIsEvent(), "SubmitEvent must set IsEvent=true")
	assert.False(t, fake.sendPromptReqs[1].GetIsEvent(), "Submit must set IsEvent=false")
	fake.mu.Unlock()

	// SetAutoApprove calls RPC and updates Info().
	require.NoError(t, conv.SetAutoApprove("prod-us", true))
	assert.Equal(t, []string{"prod-us"}, conv.Info().AutoApproved)
	fake.mu.Lock()
	require.Len(t, fake.setAutoApproveReqs, 1)
	assert.Equal(t, "prod-us", fake.setAutoApproveReqs[0].GetCluster())
	assert.True(t, fake.setAutoApproveReqs[0].GetApproved())
	fake.mu.Unlock()

	// Replay sequence (seq <= initialLastSeq=5): AssistantDelta -> ToolCall -> AssistantDone(with accumulated text)
	// must NOT duplicate the assistant entry and must tag EventTurnEnded with Replay=true.
	var received []agent.Event
	unsub := conv.Subscribe(func(ev agent.Event) {
		received = append(received, ev)
	})
	defer unsub()

	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   1,
		Event: &scryv1.TranscriptEvent_UserPrompt{UserPrompt: &scryv1.UserPromptEvent{Text: "check pods"}},
	})
	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   2,
		Event: &scryv1.TranscriptEvent_AssistantDelta{AssistantDelta: &scryv1.AssistantDeltaEvent{Text: "Checking pods now."}},
	})
	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   3,
		Event: &scryv1.TranscriptEvent_ToolCall{ToolCall: &scryv1.ToolCallEvent{CallId: "c1", Name: "list_pods"}},
	})
	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   4,
		Event: &scryv1.TranscriptEvent_AssistantDone{AssistantDone: &scryv1.AssistantDoneEvent{Text: "Checking pods now.", StopReason: "end_turn"}},
	})
	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   5,
		Event: &scryv1.TranscriptEvent_Notice{Notice: &scryv1.NoticeEvent{Level: "warn", Text: "max steps reached"}},
	})

	assistantCount := 0
	noticeCount := 0
	for _, entry := range conv.Transcript() {
		if entry.Kind == agent.EntryAssistant {
			assistantCount++
		}
		if entry.Kind == agent.EntryNotice && entry.Level == agent.NoticeWarn && entry.Text == "max steps reached" {
			noticeCount++
		}
	}
	assert.Equal(t, 1, assistantCount, "AssistantDone must not duplicate streamed assistant text after a tool call")
	assert.Equal(t, 1, noticeCount, "NoticeEvent must append EntryNotice with parsed level")

	var sawReplayTurnEnd bool
	for _, ev := range received {
		if ev.Kind == agent.EventTurnEnded && ev.Replay {
			sawReplayTurnEnd = true
		}
	}
	assert.True(t, sawReplayTurnEnd, "historical replay EventTurnEnded must have Replay=true")

	// SessionClosed invokes callback and clears busy.
	closedCalled := false
	conv.onSessionClosed = func() { closedCalled = true }
	conv.mu.Lock()
	conv.busy = true
	conv.mu.Unlock()
	conv.handleTranscriptEvent(&scryv1.TranscriptEvent{
		Seq:   6,
		Event: &scryv1.TranscriptEvent_SessionClosed{SessionClosed: &scryv1.SessionClosedEvent{}},
	})
	assert.True(t, closedCalled)
	assert.False(t, conv.Busy())

	// Cancel() reconciles busy=false when StopTurn returns Stopped:false.
	conv.mu.Lock()
	conv.busy = true
	conv.mu.Unlock()
	conv.Cancel()
	require.Eventually(t, func() bool { return !conv.Busy() }, 2*time.Second, 10*time.Millisecond)
}

func TestAgentRemoteWatchesAndMarkRead(t *testing.T) {
	fake := &fakeAgentServiceClient{
		watches: []*scryv1.WatchInfo{
			{
				Id:        "w-1",
				Label:     "crashloop",
				Kind:      "pod",
				Cluster:   "prod-us",
				Namespace: "payments",
				Resource:  "api-0",
				Action:    "triage",
				ExpiresAt: timestamppb.New(time.Now().Add(10 * time.Minute)),
			},
		},
	}

	// Wire a bufconn gRPC server exposing our fake AgentServiceClient via a thin
	// AgentServiceServer adapter so remote.Client talks over real gRPC.
	gs := grpc.NewServer()
	scryv1.RegisterAgentServiceServer(gs, &fakeAgentServiceServerAdapter{fake: fake})
	lis := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() {
		gs.Stop()
		_ = lis.Close()
	})
	go func() { _ = gs.Serve(lis) }()

	rc, err := remote.DialBufconn(func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	e := newRemoteWireEnv(t, "prod-us")
	e.app.wsMu.Lock()
	e.app.remoteClient = rc
	e.app.remoteWSID = "default"
	e.app.remoteCtx = context.Background()
	e.app.wsMu.Unlock()

	// listWatches routes through AgentService.ListWatches and updates watchCount.
	entries := e.app.listWatches()
	require.Len(t, entries, 1)
	assert.Equal(t, "w-1", entries[0].ID)
	assert.Equal(t, "payments/api-0", entries[0].Target)
	assert.Equal(t, 1, e.app.watchCount())

	// cancelWatch routes through AgentService.CancelWatch.
	require.NoError(t, e.app.cancelWatch("w-1"))
	assert.Empty(t, e.app.listWatches())
	assert.Equal(t, 0, e.app.watchCount())

	// Focusing an unread remote session calls AgentService.MarkRead.
	sess := &agentSession{ID: "sess-unread", Unread: true, remote: true}
	e.app.markSessionRead(sess)
	assert.False(t, sess.Unread)
	require.Eventually(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.markReadIDs) == 1 && fake.markReadIDs[0] == "sess-unread"
	}, 2*time.Second, 10*time.Millisecond)
}

type fakeAgentServiceServerAdapter struct {
	scryv1.UnimplementedAgentServiceServer
	fake *fakeAgentServiceClient
}

func (a *fakeAgentServiceServerAdapter) ListWatches(ctx context.Context, req *scryv1.ListWatchesRequest) (*scryv1.ListWatchesResponse, error) {
	return a.fake.ListWatches(ctx, req)
}

func (a *fakeAgentServiceServerAdapter) CancelWatch(ctx context.Context, req *scryv1.CancelWatchRequest) (*scryv1.CancelWatchResponse, error) {
	return a.fake.CancelWatch(ctx, req)
}

func (a *fakeAgentServiceServerAdapter) MarkRead(ctx context.Context, req *scryv1.MarkReadRequest) (*scryv1.MarkReadResponse, error) {
	return a.fake.MarkRead(ctx, req)
}

func TestAgentRemoteReplaySuppressesPanelLiveSideEffects(t *testing.T) {
	e := newRemoteWireEnv(t, "prod-us")
	fake := &fakeAgentServiceClient{}
	conv := newRemoteConversation(context.Background(), fake, "default", &scryv1.SessionSnapshot{
		SessionId: "sess-replay",
		LastSeq:   2,
	})
	host := e.app.newAgentHost()
	var (
		finishedCalled bool
		turnEndCalled  bool
		flashedStopped bool
	)
	host.finished = func() { finishedCalled = true }
	host.onTurnEnd = func(agent.StopReason) { turnEndCalled = true }
	host.flash = func(_ model.FlashLevel, msg string) {
		if strings.Contains(msg, "stopped") {
			flashedStopped = true
		}
	}

	p := newAgentPanel(host, conv)
	t.Cleanup(p.Close)

	p.apply(&agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd, Replay: true})
	p.apply(&agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopCanceled, Replay: true})

	assert.False(t, finishedCalled, "replay EventTurnEnded must not fire finished/PulseGood")
	assert.False(t, turnEndCalled, "replay EventTurnEnded must not fire onTurnEnd")
	assert.False(t, flashedStopped, "replay StopCanceled must not flash 'agent: stopped'")

	// Live EventTurnEnded still fires normally.
	p.apply(&agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd, Replay: false})
	assert.True(t, finishedCalled)
	assert.True(t, turnEndCalled)
}

func TestAgentRemoteResolveApprovalErrorSurfaced(t *testing.T) {
	fake := &fakeAgentServiceClient{
		resolveErr: errors.New("daemon unavailable"),
	}
	e := newRemoteWireEnv(t, "prod-us")
	conv := newRemoteConversation(context.Background(), fake, "default", &scryv1.SessionSnapshot{
		SessionId: "sess-err",
	})
	p := newAgentPanel(e.app.newAgentHost(), conv)
	t.Cleanup(p.Close)
	sess := &agentSession{ID: "sess-err", Conv: conv, Panel: p, remote: true}
	e.app.agentSessions = []*agentSession{sess}
	e.app.activeSessionID = sess.ID
	e.app.agentPanel = p
	e.app.agentBody.panel = p
	e.app.agentBody.shown = true

	e.app.handleRemoteApproval(sess, &scryv1.PendingApproval{
		ApprovalId: "ap-err",
		Verb:       "delete",
		Object:     "pod/web-0",
		Summary:    "Delete pod/web-0",
	})
	require.NotNil(t, p.pendingApproval)
	p.resolvePendingApproval(agent.ApproveOnce)

	pumpUntil(t, e, "approval cleared after error", func() bool {
		return sess.pendingApprovalID == ""
	})
}

type deadlockTestAgentServer struct {
	scryv1.UnimplementedAgentServiceServer

	closedCh    chan struct{}
	inUIQueueCh chan struct{}
	closeOnce   sync.Once
	streamReady chan struct{}
	readyOnce   sync.Once
}

func (s *deadlockTestAgentServer) WatchTranscript(_ *scryv1.WatchTranscriptRequest, stream grpc.ServerStreamingServer[scryv1.TranscriptEvent]) error {
	s.readyOnce.Do(func() { close(s.streamReady) })
	select {
	case <-s.closedCh:
		return stream.Send(&scryv1.TranscriptEvent{
			Seq:   1,
			Event: &scryv1.TranscriptEvent_SessionClosed{SessionClosed: &scryv1.SessionClosedEvent{}},
		})
	case <-stream.Context().Done():
		return stream.Context().Err()
	}
}

func (s *deadlockTestAgentServer) CloseSession(ctx context.Context, _ *scryv1.CloseSessionRequest) (*scryv1.CloseSessionResponse, error) {
	s.closeOnce.Do(func() { close(s.closedCh) })
	// Wait until watchLoop has received SESSION_CLOSED and entered QueueUpdateDraw
	// before returning, deterministically triggering the exact Ctrl-W interleaving.
	select {
	case <-s.inUIQueueCh:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return &scryv1.CloseSessionResponse{}, nil
}

func TestAgentRemoteCtrlWNoDeadlockOnSessionClosed(t *testing.T) {
	srv := &deadlockTestAgentServer{
		closedCh:    make(chan struct{}),
		inUIQueueCh: make(chan struct{}),
		streamReady: make(chan struct{}),
	}
	gs := grpc.NewServer()
	scryv1.RegisterAgentServiceServer(gs, srv)
	lis := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() {
		gs.Stop()
		_ = lis.Close()
	})
	go func() { _ = gs.Serve(lis) }()

	rc, err := remote.DialBufconn(func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	e := newRemoteWireEnv(t, "prod-us")
	e.app.wsMu.Lock()
	e.app.remoteClient = rc
	e.app.remoteWSID = "default"
	e.app.remoteCtx = context.Background()
	e.app.wsMu.Unlock()

	// Simulate real tview.Application.QueueUpdateDraw: an unbuffered channel
	// drained by a single UI goroutine, blocking callers while the UI goroutine
	// is busy inside closeActiveAgentTab().
	uiCh := make(chan func())
	stopUI := make(chan struct{})
	uiDone := make(chan struct{})
	var notifyOnce sync.Once
	enqueueBlocking := func(fn func()) {
		notifyOnce.Do(func() { close(srv.inUIQueueCh) })
		done := make(chan struct{})
		select {
		case uiCh <- func() {
			defer close(done)
			fn()
		}:
		case <-stopUI:
			return
		}
		select {
		case <-done:
		case <-stopUI:
		}
	}
	e.app.agentUI = enqueueBlocking
	e.app.agentQueue = enqueueBlocking

	go func() {
		defer close(uiDone)
		for {
			select {
			case fn := <-uiCh:
				fn()
			case <-stopUI:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stopUI)
		<-uiDone
	})

	// Hydrate a remote session on the UI goroutine and wait for WatchTranscript.
	var conv *remoteConversation
	initDone := make(chan struct{})
	uiCh <- func() {
		defer close(initDone)
		sess := e.app.hydrateRemoteSession(context.Background(), rc, "default", &scryv1.SessionSnapshot{
			SessionId:     "sess-deadlock",
			WritesEnabled: true,
		})
		conv = sess.Conv.(*remoteConversation)
		e.app.agentSessions = []*agentSession{sess}
		e.app.activeSessionID = sess.ID
		e.app.agentPanel = sess.Panel
		e.app.agentBody.panel = sess.Panel
		e.app.agentBody.shown = true
	}
	<-initDone

	select {
	case <-srv.streamReady:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for WatchTranscript stream")
	}

	// Trigger Ctrl-W (closeActiveAgentTab) ON the UI goroutine. While it is
	// running, CloseSession releases SESSION_CLOSED and blocks until watchLoop
	// is stuck inside enqueueBlocking (QueueUpdateDraw). Close() must NOT block
	// on <-conv.done or this deadlocks immediately.
	closeDone := make(chan struct{})
	uiCh <- func() {
		defer close(closeDone)
		e.app.closeActiveAgentTab()
	}

	select {
	case <-closeDone:
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock: closeActiveAgentTab blocked on watchLoop's QueueUpdateDraw")
	}

	// watchLoop must also exit promptly once the UI goroutine drains the queued callback.
	select {
	case <-conv.done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for remoteConversation watchLoop to exit")
	}
}

func TestAgentRemoteNoCredentialsShowsSetupInstructions(t *testing.T) {
	opener := func(_ context.Context, _ agent.Deps) (agent.Conversation, error) {
		t.Fatal("opener must not be called when no credentials exist")
		return nil, errors.New("unexpected")
	}
	dialer := startRemoteAgentServer(t, opener)

	rc, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	cfg := mock.NewMockConfig(t)
	// No cfg.Scry.Agent configured.
	pump := &uiPump{ch: make(chan func(), 256)}
	a := NewApp(cfg)
	a.agentQueue = pump.post
	a.agentUI = pump.post
	a.agentFind = func(context.Context) []discover.Candidate { return nil }
	a.SetAgentOpener(opener)
	require.NoError(t, a.Init("v0.0.0", 10))
	a.agentBody.SetRect(0, 0, 160, 40)
	t.Cleanup(a.closeAgent)

	e := &wireEnv{t: t, app: a, pump: pump}
	attachFakeCluster(t, e, "remote-nocreds")
	stop := a.AttachRemote(rc, "default")
	t.Cleanup(stop)

	a.showAgent(true)
	require.NotNil(t, a.agentPanel)
	assert.Nil(t, a.agentPanel.Conversation(), "must not silently open an empty remote session")

	pumpUntil(t, e, "no credentials notice shown", func() bool {
		return a.agentPanel.host.problem == agentNoCredentials
	})
	assert.Contains(t, a.agentPanel.host.fix, "ANTHROPIC_API_KEY")
}

func TestAgentRemoteActiveTurnEndMarksReadAndCtrlLFlashesTabLabel(t *testing.T) {
	opener := func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		prov := agenttest.NewProvider(
			agenttest.TextStep("Cluster looks healthy.", 10, agent.StopEnd),
		)
		return loop.New(&loop.Options{
			Provider: prov,
			Tools:    &remoteTestToolSet{},
			Context:  d.WorkspaceContext,
		}), nil
	}
	dialer := startRemoteAgentServer(t, opener)

	rc, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	e := newRemoteWireEnv(t, "remote-unread")
	var flashes []string
	var fmu sync.Mutex
	e.app.flashFn = func(_ model.FlashLevel, msg string) {
		fmu.Lock()
		flashes = append(flashes, msg)
		fmu.Unlock()
	}
	stop := e.app.AttachRemote(rc, "default")
	t.Cleanup(stop)

	// Open Tab #1 and run a turn to completion while Tab #1 is active and drawer is open.
	e.app.showAgent(true)
	require.Len(t, e.app.agentSessions, 1)
	sess1 := e.app.agentSessions[0]

	sess1.Panel.submit("check pods")
	pumpUntil(t, e, "tab 1 turn completes", func() bool {
		return !sess1.Panel.Busy() &&
			strings.Contains(panelTranscriptText(sess1.Panel), "Cluster looks healthy.")
	})
	assert.False(t, sess1.Unread, "active open tab must stay read when its turn finishes")

	// Wait for the server snapshot to reflect Unread=false after MarkRead.
	require.Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		stream, err := rc.Agent().WatchSessions(ctx, &scryv1.WatchSessionsRequest{})
		if err != nil {
			return false
		}
		ev, err := stream.Recv()
		if err != nil {
			return false
		}
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sess1.ID {
				return !s.GetUnread()
			}
		}
		return false
	}, 2*time.Second, 20*time.Millisecond, "server must mark active open tab read")

	// Open Tab #2 (Ctrl-L): must flash "Agent #2" (not raw sess-...) and Tab #1 must stay read.
	e.app.newAgentSession()
	require.Len(t, e.app.agentSessions, 2)

	fmu.Lock()
	lastFlash := ""
	if len(flashes) > 0 {
		lastFlash = flashes[len(flashes)-1]
	}
	fmu.Unlock()
	assert.Equal(t, "agent: started Agent #2", lastFlash)

	// Drain any WatchSessions updates triggered by creating Tab #2.
	for range 5 {
		select {
		case fn := <-e.pump.ch:
			fn()
		case <-time.After(30 * time.Millisecond):
		}
	}
	assert.False(t, sess1.Unread, "opening Tab #2 must not flip Tab #1 to unread")
}

// The daemon marks a session unread in the event after the one that ends the
// turn, so MarkRead can reach it too early and the unread snapshot can arrive
// once another tab is active.
func TestAgentRemoteLateUnreadOfAViewedTurn(t *testing.T) {
	e := newRemoteWireEnv(t, "remote-late-unread")
	snap := func(seq uint64, st scryv1.SessionStatus, unread bool) []*scryv1.SessionSnapshot {
		return []*scryv1.SessionSnapshot{{SessionId: "s1", LastSeq: seq, Status: st, Unread: unread}}
	}
	const (
		idle    = scryv1.SessionStatus_SESSION_STATUS_IDLE
		running = scryv1.SessionStatus_SESSION_STATUS_RUNNING
	)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dialer := startRemoteAgentServer(t, func(context.Context, agent.Deps) (agent.Conversation, error) {
		return nil, errors.New("no turns in this test")
	})
	rc, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })
	apply := func(s []*scryv1.SessionSnapshot) { e.app.applyRemoteSessions(ctx, rc, "default", s) }

	apply(snap(3, running, false))
	sess := e.app.findAgentSession("s1")
	require.NotNil(t, sess)
	e.app.showAgent(true)
	e.app.activeSessionID = "s1"
	conv, ok := sess.Conv.(*remoteConversation)
	require.True(t, ok)
	conv.mu.Lock()
	conv.lastSeq = 4 // The event that ended the turn.
	conv.mu.Unlock()

	e.app.onAgentTurnEnd(sess, agent.StopEnd)
	e.app.activeSessionID = "s2"

	apply(snap(2, idle, false)) // Queued before the turn: settles nothing.
	apply(snap(4, running, false))
	apply(snap(5, idle, true))
	assert.False(t, sess.Unread, "the turn was seen as it ended")
	apply(snap(5, idle, true))
	assert.False(t, sess.Unread, "the same mark, sent again before MarkRead lands")

	apply(snap(6, idle, false)) // MarkRead landed.
	apply(snap(8, idle, true))
	assert.True(t, sess.Unread, "news after that is unread")
}
