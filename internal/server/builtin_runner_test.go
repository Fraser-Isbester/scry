// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/agenttest"
	"github.com/fraser-isbester/scry/internal/agent/loop"
	"github.com/fraser-isbester/scry/internal/agent/tools"
	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:funlen // One scenario, told in order.
func TestBuiltinRunnerDisconnectReconnectAndNavigation(t *testing.T) {
	gate := make(chan struct{})
	prov := agenttest.NewProvider(
		// Turn 1, Step 1: call navigate_view to mutate the server's workspace store.
		agenttest.ToolUseStep(agenttest.Call("call-nav-1", "navigate_view", map[string]any{
			"view":      "pods",
			"namespace": "payments",
			"filter":    "checkout",
		})),
		// Turn 1, Step 2: stream assistant response after navigation succeeds.
		agenttest.TextStep("Navigated to payments/checkout pods.", 10, agent.StopEnd),
		// Turn 2: follow-up turn on the same persistent conversation.
		agenttest.TextStep("Still watching payments.", 12, agent.StopEnd),
	)

	var (
		navStartedOnce sync.Once
		navStarted     = make(chan struct{})
	)
	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
			navTools := tools.NewNavigateTools(&gatedNavigator{
				inner: d.Navigator,
				onCall: func() {
					navStartedOnce.Do(func() { close(navStarted) })
					<-gate
				},
			})
			return loop.New(&loop.Options{
				Provider: prov,
				Tools:    navTools,
				Context:  d.WorkspaceContext,
			}), nil
		},
	})

	_, conn1, newConn := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
		InitialWorkspace: &workspace.State{
			Fleet: workspace.FleetSelection{
				Contexts: []string{"prod-us"},
				Primary:  "prod-us",
			},
			Stack: []workspace.ViewState{
				workspace.TableView{
					GVR:       *client.NewGVR("v1/pods"),
					Namespace: client.NamespaceAll,
				},
			},
		},
	})

	// Client 1 creates a session and sends a prompt.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	agent1 := scryv1.NewAgentServiceClient(conn1)

	created, err := agent1.CreateSession(ctx1, &scryv1.CreateSessionRequest{
		WorkspaceId: server.DefaultWorkspaceID,
		Title:       "triage payments",
		Mode:        scryv1.AgentMode_AGENT_MODE_SAFETY,
	})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()
	require.NotEmpty(t, sid)

	_, err = agent1.SendPrompt(ctx1, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "show checkout pods in payments",
	})
	require.NoError(t, err)

	// Wait until the server-hosted agent is mid-turn inside navigate_view.
	select {
	case <-navStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for navigate_view tool execution to start")
	}

	// Simulate TUI 1 Ctrl-C / complete disconnect mid-turn.
	cancel1()
	_ = conn1.Close()

	// Unblock navigate_view while NO client is connected.
	close(gate)

	// Reconnect a brand-new client (Client 2).
	conn2 := newConn()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()

	agent2 := scryv1.NewAgentServiceClient(conn2)
	ws2 := scryv1.NewWorkspaceServiceClient(conn2)

	// 1. WatchSessions should show the session surviving and reaching IDLE.
	sessStream, err := agent2.WatchSessions(ctx2, &scryv1.WatchSessionsRequest{})
	require.NoError(t, err)

	var idleSnap *scryv1.SessionSnapshot
	for idleSnap == nil {
		ev, recvErr := sessStream.Recv()
		require.NoError(t, recvErr)
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sid && s.GetStatus() == scryv1.SessionStatus_SESSION_STATUS_IDLE && s.GetPromptCount() == 1 {
				idleSnap = s
			}
		}
	}
	assert.Equal(t, "triage payments", idleSnap.GetTitle())

	// 2. WatchTranscript(since_seq=0) should replay the full durable transcript.
	txCtx, txCancel := context.WithTimeout(ctx2, 3*time.Second)
	txStream, err := agent2.WatchTranscript(txCtx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  0,
	})
	require.NoError(t, err)

	var (
		gotPrompt     bool
		gotToolCall   bool
		gotToolResult bool
		deltas        strings.Builder
		doneText      string
	)
	for doneText == "" {
		ev, recvErr := txStream.Recv()
		require.NoError(t, recvErr)
		switch p := ev.GetEvent().(type) {
		case *scryv1.TranscriptEvent_UserPrompt:
			if p.UserPrompt.GetText() == "show checkout pods in payments" {
				gotPrompt = true
			}
		case *scryv1.TranscriptEvent_ToolCall:
			if p.ToolCall.GetCallId() == "call-nav-1" && p.ToolCall.GetName() == "navigate_view" {
				gotToolCall = true
			}
		case *scryv1.TranscriptEvent_ToolResult:
			if p.ToolResult.GetCallId() == "call-nav-1" && !p.ToolResult.GetIsError() {
				gotToolResult = true
			}
		case *scryv1.TranscriptEvent_AssistantDelta:
			deltas.WriteString(p.AssistantDelta.GetText())
		case *scryv1.TranscriptEvent_AssistantDone:
			doneText = p.AssistantDone.GetText()
		}
	}
	txCancel()

	assert.True(t, gotPrompt, "expected UserPrompt event in replayed transcript")
	assert.True(t, gotToolCall, "expected ToolCall event for navigate_view")
	assert.True(t, gotToolResult, "expected successful ToolResult event for navigate_view")
	assert.Equal(t, "Navigated to payments/checkout pods.", deltas.String())
	assert.Equal(t, "Navigated to payments/checkout pods.", doneText)

	// 3. WatchWorkspace should reflect the workspace navigation driven by the server-hosted agent.
	wsCtx, wsCancel := context.WithTimeout(ctx2, 2*time.Second)
	wsStream, err := ws2.WatchWorkspace(wsCtx, &scryv1.WatchWorkspaceRequest{
		WorkspaceId: server.DefaultWorkspaceID,
	})
	require.NoError(t, err)
	wsEv, err := wsStream.Recv()
	require.NoError(t, err)
	wsCancel()

	stack := wsEv.GetState().GetStack()
	require.NotEmpty(t, stack)
	top := stack[len(stack)-1].GetTable()
	require.NotNil(t, top)
	assert.Equal(t, "payments", top.GetNamespace())
	assert.Equal(t, "checkout", top.GetFilter())

	// 4. Verify WorkspaceContext was injected into the provider's system prompt.
	reqs := prov.Requests()
	require.NotEmpty(t, reqs)
	assert.Contains(t, reqs[0].System, "workspace: default")
	assert.Contains(t, reqs[0].System, "legal workspace actions:")

	// 5. Send a second prompt from Client 2 and verify multi-turn history persists.
	_, err = agent2.SendPrompt(ctx2, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "are we still in payments?",
	})
	require.NoError(t, err)

	tx2Ctx, tx2Cancel := context.WithTimeout(ctx2, 3*time.Second)
	tx2Stream, err := agent2.WatchTranscript(tx2Ctx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  idleSnap.GetLastSeq(),
	})
	require.NoError(t, err)

	var turn2Done string
	for turn2Done == "" {
		ev, recvErr := tx2Stream.Recv()
		require.NoError(t, recvErr)
		if d := ev.GetAssistantDone(); d != nil {
			turn2Done = d.GetText()
		}
	}
	tx2Cancel()
	assert.Equal(t, "Still watching payments.", turn2Done)

	reqs = prov.Requests()
	require.Len(t, reqs, 3)
	// Turn 2's request should carry Turn 1's conversation history.
	assert.GreaterOrEqual(t, len(reqs[2].Messages), 3)
}

//nolint:funlen // One scenario, told in order.
func TestBuiltinRunnerApprovalSurvivesClientDisconnect(t *testing.T) {
	prov := agenttest.NewProvider(
		agenttest.ToolUseStep(agenttest.Call("call-scale-1", "scale_deploy", map[string]any{
			"name":     "api",
			"replicas": 5,
		})),
		agenttest.TextStep("Scaled api to 5 replicas.", 8, agent.StopEnd),
	)

	var (
		mu          sync.Mutex
		gotDecision agent.Decision
		called      bool
	)

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
			return loop.New(&loop.Options{
				Provider: prov,
				Tools: &approvalTestToolSet{
					approver: d.Approver,
					onDecision: func(dec agent.Decision) {
						mu.Lock()
						gotDecision = dec
						called = true
						mu.Unlock()
					},
				},
			}), nil
		},
	})

	_, conn1, newConn := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	// Client 1 creates a session and triggers a mutating tool that requires approval.
	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	agent1 := scryv1.NewAgentServiceClient(conn1)

	created, err := agent1.CreateSession(ctx1, &scryv1.CreateSessionRequest{
		Title: "scale api",
		Mode:  scryv1.AgentMode_AGENT_MODE_SAFETY,
	})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	sessWatch1, err := agent1.WatchSessions(ctx1, &scryv1.WatchSessionsRequest{})
	require.NoError(t, err)

	_, err = agent1.SendPrompt(ctx1, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "scale api to 5",
	})
	require.NoError(t, err)

	var pending1 *scryv1.PendingApproval
	for pending1 == nil {
		ev, recvErr := sessWatch1.Recv()
		require.NoError(t, recvErr)
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sid && s.GetPendingApproval() != nil {
				pending1 = s.GetPendingApproval()
			}
		}
	}
	assert.NotEmpty(t, pending1.GetApprovalId())
	assert.Equal(t, "scale deploy/api to 5", pending1.GetSummary())
	assert.Equal(t, "- replicas: 2\n+ replicas: 5", pending1.GetDiff())
	assert.Equal(t, []string{"prod-us"}, pending1.GetClusters())
	assert.True(t, pending1.GetCanTrust())

	// Disconnect Client 1 completely while blocked on approval.
	cancel1()
	_ = conn1.Close()

	// Brand-new Client 2 connects, sees the pending approval, and resolves it.
	conn2 := newConn()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	agent2 := scryv1.NewAgentServiceClient(conn2)

	sessWatch2, err := agent2.WatchSessions(ctx2, &scryv1.WatchSessionsRequest{})
	require.NoError(t, err)

	var pending2 *scryv1.PendingApproval
	for pending2 == nil {
		ev, recvErr := sessWatch2.Recv()
		require.NoError(t, recvErr)
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sid && s.GetPendingApproval() != nil {
				pending2 = s.GetPendingApproval()
			}
		}
	}
	assert.Equal(t, pending1.GetApprovalId(), pending2.GetApprovalId())

	_, err = agent2.ResolveApproval(ctx2, &scryv1.ResolveApprovalRequest{
		SessionId:  sid,
		ApprovalId: pending2.GetApprovalId(),
		Decision:   scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
	})
	require.NoError(t, err)

	// Wait for the turn to complete and return to IDLE.
	var finished bool
	for !finished {
		ev, recvErr := sessWatch2.Recv()
		require.NoError(t, recvErr)
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sid && s.GetStatus() == scryv1.SessionStatus_SESSION_STATUS_IDLE && s.GetPendingApproval() == nil {
				finished = true
			}
		}
	}

	mu.Lock()
	assert.True(t, called)
	assert.Equal(t, agent.ApproveOnce, gotDecision)
	mu.Unlock()

	// Verify the full transcript includes approval requested/resolved, tool result, and assistant done.
	txCtx, txCancel := context.WithTimeout(ctx2, 3*time.Second)
	txStream, err := agent2.WatchTranscript(txCtx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  0,
	})
	require.NoError(t, err)

	var (
		gotReq, gotRes, gotToolRes bool
		doneText                   string
	)
	for doneText == "" {
		ev, recvErr := txStream.Recv()
		require.NoError(t, recvErr)
		switch p := ev.GetEvent().(type) {
		case *scryv1.TranscriptEvent_ApprovalRequested:
			gotReq = true
		case *scryv1.TranscriptEvent_ApprovalResolved:
			if p.ApprovalResolved.GetDecision() == scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE {
				gotRes = true
			}
		case *scryv1.TranscriptEvent_ToolResult:
			if p.ToolResult.GetCallId() == "call-scale-1" && !p.ToolResult.GetIsError() {
				gotToolRes = true
			}
		case *scryv1.TranscriptEvent_AssistantDone:
			doneText = p.AssistantDone.GetText()
		}
	}
	txCancel()

	assert.True(t, gotReq, "expected ApprovalRequested in transcript")
	assert.True(t, gotRes, "expected ApprovalResolved in transcript")
	assert.True(t, gotToolRes, "expected successful ToolResult in transcript")
	assert.Equal(t, "Scaled api to 5 replicas.", doneText)
}

func TestBuiltinRunnerStopTurnCancelsRunningTurn(t *testing.T) {
	prov := agenttest.NewProvider(
		// Step 1 blocks until canceled by StopTurn.
		agenttest.Step{
			Events: []agent.StreamEvent{{Kind: agent.StreamText, Text: "Working..."}},
			Block:  true,
		},
		// Step 2 answers a follow-up prompt after cancellation.
		agenttest.TextStep("Recovered cleanly.", 10, agent.StopEnd),
	)

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: func(_ context.Context, _ agent.Deps) (agent.Conversation, error) {
			return loop.New(&loop.Options{
				Provider: prov,
				Tools:    &emptyToolSet{},
			}), nil
		},
	})

	_, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	agentClient := scryv1.NewAgentServiceClient(conn)

	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{
		Title: "cancel test",
	})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	txCtx, txCancel := context.WithTimeout(ctx, 3*time.Second)
	txStream, err := agentClient.WatchTranscript(txCtx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  0,
	})
	require.NoError(t, err)

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "long task",
	})
	require.NoError(t, err)

	// Wait until the first delta arrives so we know the turn is actively streaming.
	for {
		ev, recvErr := txStream.Recv()
		require.NoError(t, recvErr)
		if d := ev.GetAssistantDelta(); d != nil && d.GetText() == "Working..." {
			break
		}
	}
	txCancel()

	stopResp, err := agentClient.StopTurn(ctx, &scryv1.StopTurnRequest{SessionId: sid})
	require.NoError(t, err)
	assert.True(t, stopResp.GetStopped())

	// Follow-up prompt must succeed without ErrBusy.
	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "try again",
	})
	require.NoError(t, err)

	tx2Ctx, tx2Cancel := context.WithTimeout(ctx, 3*time.Second)
	tx2Stream, err := agentClient.WatchTranscript(tx2Ctx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  0,
	})
	require.NoError(t, err)

	var recovered string
	for recovered == "" {
		ev, recvErr := tx2Stream.Recv()
		require.NoError(t, recvErr)
		if d := ev.GetAssistantDone(); d != nil {
			recovered = d.GetText()
		}
	}
	tx2Cancel()
	assert.Equal(t, "Recovered cleanly.", recovered)
}

type gatedNavigator struct {
	inner  agent.Navigator
	onCall func()
}

func (g *gatedNavigator) Navigate(ctx context.Context, target *agent.NavTarget) error {
	if g.onCall != nil {
		g.onCall()
	}
	return g.inner.Navigate(ctx, target)
}

type approvalTestToolSet struct {
	approver   agent.Approver
	onDecision func(agent.Decision)
}

func (*approvalTestToolSet) Specs() []agent.ToolSpec {
	return []agent.ToolSpec{{
		Name:        "scale_deploy",
		Description: "scale deployment",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Mutating:    true,
	}}
}

func (*approvalTestToolSet) Describe(agent.ToolCall) agent.Action {
	return agent.Action{
		Verb:     "scale",
		Object:   "deploy/api",
		Cluster:  "prod-us",
		Mutating: true,
	}
}

func (s *approvalTestToolSet) Call(ctx context.Context, c agent.ToolCall) agent.ToolResult {
	dec, err := s.approver.Approve(ctx, &agent.Approval{
		Tool:     c.Name,
		Action:   s.Describe(c),
		Summary:  "scale deploy/api to 5",
		Detail:   "- replicas: 2\n+ replicas: 5",
		CanTrust: true,
	})
	if err != nil {
		return agent.ToolResult{CallID: c.ID, Text: err.Error(), IsError: true}
	}
	if s.onDecision != nil {
		s.onDecision(dec)
	}
	if dec == agent.Deny {
		return agent.ToolResult{CallID: c.ID, Text: "denied", IsError: true}
	}
	return agent.ToolResult{CallID: c.ID, Text: "scaled deploy/api to 5"}
}

type emptyToolSet struct{}

func (*emptyToolSet) Specs() []agent.ToolSpec                { return nil }
func (*emptyToolSet) Describe(c agent.ToolCall) agent.Action { return agent.Action{Verb: c.Name} }
func (*emptyToolSet) Call(_ context.Context, c agent.ToolCall) agent.ToolResult {
	return agent.ToolResult{CallID: c.ID, Text: "unknown tool", IsError: true}
}

type stubK8sEventSource struct{}

func (stubK8sEventSource) Subscribe(ctx context.Context, _ *watch.Spec) (<-chan watch.K8sEvent, error) {
	ch := make(chan watch.K8sEvent)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

func TestBuiltinRunnerWatchToolRouting(t *testing.T) {
	wm := watch.NewManager(&watch.Options{
		K8sEvents: stubK8sEventSource{},
	})
	t.Cleanup(wm.Close)

	prov := agenttest.NewProvider(
		agenttest.ToolUseStep(agenttest.Call("call-watch-1", "watch_condition", map[string]any{
			"label":     "payments-oom",
			"kind":      "k8s_event",
			"namespace": "payments",
			"reason":    "OOMKilled",
			"on_fire":   "notify",
		})),
		agenttest.TextStep("Watch registered.", 10, agent.StopEnd),
	)

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Watches: wm,
		Opener: func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
			var watchSet agent.ToolSet
			for _, extra := range d.ExtraTools {
				if extra.Prefix == "watch" {
					watchSet = extra.Set
					break
				}
			}
			require.NotNil(t, watchSet, "expected BuiltinRunner to wire watch ExtraTools")
			return loop.New(&loop.Options{
				Provider: prov,
				Tools:    watchSet,
				Context:  d.WorkspaceContext,
			}), nil
		},
	})

	_, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{
		WorkspaceId: server.DefaultWorkspaceID,
	})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "watch payments for OOMKilled",
	})
	require.NoError(t, err)

	txStream, err := agentClient.WatchTranscript(ctx, &scryv1.WatchTranscriptRequest{
		SessionId: sid,
		SinceSeq:  0,
	})
	require.NoError(t, err)

	for {
		ev, recvErr := txStream.Recv()
		require.NoError(t, recvErr)
		if d := ev.GetAssistantDone(); d != nil {
			assert.Equal(t, "Watch registered.", d.GetText())
			break
		}
	}

	watches := runner.Watches().List()
	require.Len(t, watches, 1)
	assert.Equal(t, sid, watches[0].SessionID, "watch must be stamped with owning session ID")
	assert.Equal(t, "payments-oom", watches[0].Label)
}
