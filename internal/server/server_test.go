// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

//nolint:gocritic // server.New takes its options by value.
func startBufconnServer(t *testing.T, opts server.Options) (*server.Server, *grpc.ClientConn, func() *grpc.ClientConn) {
	t.Helper()

	if opts.SessionDir == "" && opts.Sessions == nil {
		opts.SessionDir = t.TempDir()
	}

	srv, err := server.New(opts)
	require.NoError(t, err)

	lis, dialer := server.ListenBufconn(1024 * 1024)
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(lis)
	}()

	dialFn := func() *grpc.ClientConn {
		conn, dialErr := grpc.NewClient(
			"passthrough:///bufnet",
			grpc.WithContextDialer(dialer),
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		require.NoError(t, dialErr)
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	conn := dialFn()

	t.Cleanup(func() {
		srv.GracefulStop()
		_ = lis.Close()
		<-done
	})

	return srv, conn, dialFn
}

func TestDetachedAgentDispatchAndTUIReconnect(t *testing.T) {
	_, agentConn, newConn := startBufconnServer(t, server.Options{
		InitialWorkspace: &workspace.State{
			Fleet: workspace.FleetSelection{
				Contexts: []string{"prod-us", "dev-us"},
				Primary:  "prod-us",
			},
			Stack: []workspace.ViewState{
				workspace.TableView{
					GVR:       *client.NewGVR("v1/pods"),
					Namespace: client.NamespaceAll,
				},
			},
		},
		ReadOnlyContexts: map[string]bool{
			"prod-us": true,
		},
	})

	// Detached agent (no TUI connected) drives workspace state.
	agentWS := scryv1.NewWorkspaceServiceClient(agentConn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := agentWS.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: server.DefaultWorkspaceID,
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetNamespace{
				SetNamespace: &scryv1.SetNamespaceCommand{Namespace: "payments"},
			},
		},
	})
	require.NoError(t, err)

	_, err = agentWS.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: server.DefaultWorkspaceID,
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFilter{
				SetFilter: &scryv1.SetFilterCommand{Filter: "checkout"},
			},
		},
	})
	require.NoError(t, err)

	_, err = agentWS.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: server.DefaultWorkspaceID,
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SelectRef{
				SelectRef: &scryv1.SelectRefCommand{
					Ref: &scryv1.ResourceRef{
						Cluster:   "prod-us",
						Namespace: "payments",
						Name:      "checkout-0",
					},
				},
			},
		},
	})
	require.NoError(t, err)

	// Later, a fresh TUI client connects and watches the workspace.
	tuiConn := newConn()
	tuiWS := scryv1.NewWorkspaceServiceClient(tuiConn)
	stream, err := tuiWS.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{
		WorkspaceId: server.DefaultWorkspaceID,
	})
	require.NoError(t, err)

	ev, err := stream.Recv()
	require.NoError(t, err)
	st := ev.GetState()
	require.NotNil(t, st)
	assert.Equal(t, uint64(3), st.GetRevision())
	require.Len(t, st.GetStack(), 1)

	tv := st.GetStack()[0].GetTable()
	require.NotNil(t, tv)
	assert.Equal(t, "payments", tv.GetNamespace())
	assert.Equal(t, "checkout", tv.GetFilter())
	assert.Equal(t, "checkout-0", tv.GetSelectedRef().GetName())

	// Verify capabilities reflect read-only prod-us context.
	var mutateDenied string
	for _, d := range st.GetCapabilities().GetDenied() {
		if d.GetCapability() == scryv1.Capability_CAPABILITY_MUTATE {
			mutateDenied = d.GetReason()
		}
	}
	assert.Contains(t, mutateDenied, "read-only")
}

func TestMultiTUILockstepAndScratchWorkspaceIsolation(t *testing.T) {
	_, conn1, newConn := startBufconnServer(t, server.Options{})
	conn2 := newConn()
	conn3 := newConn()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ws1 := scryv1.NewWorkspaceServiceClient(conn1)
	ws2 := scryv1.NewWorkspaceServiceClient(conn2)
	ws3 := scryv1.NewWorkspaceServiceClient(conn3)

	stream1, err := ws1.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{WorkspaceId: "default"})
	require.NoError(t, err)
	stream2, err := ws2.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{WorkspaceId: "default"})
	require.NoError(t, err)
	scratchStream, err := ws3.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{WorkspaceId: "scratch"})
	require.NoError(t, err)

	// Drain initial snapshots.
	ev1, err := stream1.Recv()
	require.NoError(t, err)
	assert.Equal(t, "default", ev1.GetState().GetWorkspaceId())

	ev2, err := stream2.Recv()
	require.NoError(t, err)
	assert.Equal(t, "default", ev2.GetState().GetWorkspaceId())

	evScratch, err := scratchStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "scratch", evScratch.GetState().GetWorkspaceId())

	// Dispatch on "default" from TUI 1 -> both TUI 1 and TUI 2 receive it in lockstep.
	_, err = ws1.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "default",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFaultsOnly{
				SetFaultsOnly: &scryv1.SetFaultsOnlyCommand{Enabled: true},
			},
		},
	})
	require.NoError(t, err)

	u1, err := stream1.Recv()
	require.NoError(t, err)
	u2, err := stream2.Recv()
	require.NoError(t, err)
	assert.Equal(t, u1.GetState().GetRevision(), u2.GetState().GetRevision())
	assert.True(t, u1.GetState().GetStack()[0].GetTable().GetFaultsOnly())
	assert.True(t, u2.GetState().GetStack()[0].GetTable().GetFaultsOnly())

	// Dispatch on "scratch" -> only scratch watcher sees it; "default" is untouched.
	_, err = ws3.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "scratch",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFilter{
				SetFilter: &scryv1.SetFilterCommand{Filter: "canary"},
			},
		},
	})
	require.NoError(t, err)

	uScratch, err := scratchStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "scratch", uScratch.GetState().GetWorkspaceId())
	assert.Equal(t, "canary", uScratch.GetState().GetStack()[0].GetTable().GetFilter())
	assert.False(t, uScratch.GetState().GetStack()[0].GetTable().GetFaultsOnly())
}

type fakeTableProvider struct {
	rows []*scryv1.TableRow
}

//nolint:gocritic // The signature is that of TableProvider.
func (f *fakeTableProvider) WatchTable(ctx context.Context, _ workspace.FleetSelection, view workspace.TableView) (<-chan server.TableSnapshot, error) {
	ch := make(chan server.TableSnapshot, 1)
	ch <- server.TableSnapshot{
		Revision:  1,
		GVR:       view.GVR.String(),
		Namespace: view.Namespace,
		Headers: []*scryv1.TableHeader{
			{Name: "NAME", Sortable: true},
		},
		Rows: f.rows,
	}
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

func TestWatchTableWindowAndViewportSlicing(t *testing.T) {
	rows := make([]*scryv1.TableRow, 25)
	for i := range rows {
		name := fmt.Sprintf("pod-%02d", i)
		rows[i] = &scryv1.TableRow{
			Ref:   &scryv1.ResourceRef{Cluster: "dev", Namespace: "default", Name: name},
			Cells: []string{name},
		}
	}

	_, conn, _ := startBufconnServer(t, server.Options{
		TableProvider: &fakeTableProvider{rows: rows},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ws := scryv1.NewWorkspaceServiceClient(conn)
	stream, err := ws.WatchTableWindow(ctx, &scryv1.WatchTableWindowRequest{
		WorkspaceId: "default",
		Offset:      0,
		Limit:       5,
	})
	require.NoError(t, err)

	frame1, err := stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, uint32(0), frame1.GetOffset())
	assert.Equal(t, uint32(25), frame1.GetTotalCount())
	require.Len(t, frame1.GetRows(), 5)
	assert.Equal(t, "pod-00", frame1.GetRows()[0].GetRef().GetName())
	assert.Equal(t, "pod-04", frame1.GetRows()[4].GetRef().GetName())

	// Scroll viewport via SetViewport -> server re-slices and streams new window.
	_, err = ws.SetViewport(ctx, &scryv1.SetViewportRequest{
		WorkspaceId: "default",
		Offset:      10,
		Limit:       3,
		Width:       120,
		Height:      40,
	})
	require.NoError(t, err)

	frame2, err := stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, uint32(10), frame2.GetOffset())
	assert.Equal(t, uint32(25), frame2.GetTotalCount())
	require.Len(t, frame2.GetRows(), 3)
	assert.Equal(t, "pod-10", frame2.GetRows()[0].GetRef().GetName())
	assert.Equal(t, "pod-12", frame2.GetRows()[2].GetRef().GetName())
}

type approvalTestRunner struct {
	id         string
	gotDec     chan scryv1.ApprovalDecision
	turnFinish chan struct{}
}

func (r *approvalTestRunner) ID() string { return r.id }

//nolint:gocritic // The signature is that of Runner.
func (r *approvalTestRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	defer close(r.turnFinish)

	dec, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{
		ApprovalID: "appr-scale-1",
		Summary:    "scale deployment/api to 5",
		Clusters:   []string{"prod-us"},
		CanTrust:   true,
	})
	if err != nil {
		return err
	}
	r.gotDec <- dec

	_, err = sink.Append(sessionlog.EventAssistantDone, sessionlog.AssistantDonePayload{
		Text:       "scaled deployment/api to 5",
		StopReason: "end_turn",
	})
	return err
}

func TestDurablePendingApprovalSurvivesTUIDisconnect(t *testing.T) {
	runner := &approvalTestRunner{
		id:         "builtin",
		gotDec:     make(chan scryv1.ApprovalDecision, 1),
		turnFinish: make(chan struct{}),
	}

	_, conn1, newConn := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	agent1 := scryv1.NewAgentServiceClient(conn1)

	created, err := agent1.CreateSession(ctx1, &scryv1.CreateSessionRequest{
		Title: "scale check",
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

	// Wait until TUI 1 observes the PendingApproval.
	var seenApproval *scryv1.PendingApproval
	for seenApproval == nil {
		ev, recvErr := sessWatch1.Recv()
		require.NoError(t, recvErr)
		for _, s := range ev.GetSessions() {
			if s.GetSessionId() == sid && s.GetPendingApproval() != nil {
				seenApproval = s.GetPendingApproval()
			}
		}
	}
	assert.Equal(t, "appr-scale-1", seenApproval.GetApprovalId())

	// Simulate TUI 1 disconnecting completely.
	cancel1()
	_ = conn1.Close()

	// Fresh TUI 2 reconnects and resolves the durable PendingApproval.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()

	conn2 := newConn()
	agent2 := scryv1.NewAgentServiceClient(conn2)

	sessWatch2, err := agent2.WatchSessions(ctx2, &scryv1.WatchSessionsRequest{})
	require.NoError(t, err)

	initialEv, err := sessWatch2.Recv()
	require.NoError(t, err)
	require.Len(t, initialEv.GetSessions(), 1)
	require.NotNil(t, initialEv.GetSessions()[0].GetPendingApproval())
	assert.Equal(t, "appr-scale-1", initialEv.GetSessions()[0].GetPendingApproval().GetApprovalId())
	assert.Equal(t, scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL, initialEv.GetSessions()[0].GetStatus())

	_, err = agent2.ResolveApproval(ctx2, &scryv1.ResolveApprovalRequest{
		SessionId:  sid,
		ApprovalId: "appr-scale-1",
		Decision:   scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
	})
	require.NoError(t, err)

	select {
	case dec := <-runner.gotDec:
		assert.Equal(t, scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE, dec)
	case <-ctx2.Done():
		t.Fatal("timed out waiting for runner to receive approval decision")
	}

	select {
	case <-runner.turnFinish:
	case <-ctx2.Done():
		t.Fatal("timed out waiting for turn to finish")
	}

	// Verify transcript replay includes approval requested, resolved, and assistant done.
	txStream, err := agent2.WatchTranscript(ctx2, &scryv1.WatchTranscriptRequest{SessionId: sid})
	require.NoError(t, err)

	var gotReq, gotRes, gotDone bool
	for !gotDone {
		ev, recvErr := txStream.Recv()
		require.NoError(t, recvErr)
		switch ev.Event.(type) {
		case *scryv1.TranscriptEvent_ApprovalRequested:
			gotReq = true
		case *scryv1.TranscriptEvent_ApprovalResolved:
			gotRes = true
		case *scryv1.TranscriptEvent_AssistantDone:
			gotDone = true
		}
	}
	assert.True(t, gotReq)
	assert.True(t, gotRes)
	assert.True(t, gotDone)
}

//nolint:funlen // One scenario, told in order.
func TestPluggableExternalRunnerViaAttachRunner(t *testing.T) {
	srv, tuiConn, newConn := startBufconnServer(t, server.Options{
		RequireRunnerToken: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Unauthenticated AttachRunner must be rejected.
	runnerConn := newConn()
	runnerAgent := scryv1.NewAgentServiceClient(runnerConn)
	unauthStream, err := runnerAgent.AttachRunner(ctx)
	require.NoError(t, err)
	_, err = unauthStream.Recv()
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	// Issue a scoped token for runner "claude-ext".
	token := srv.IssueRunnerToken("claude-ext")
	authCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)

	// Wrong runner_id with scoped token must be rejected with PermissionDenied.
	wrongStream, err := runnerAgent.AttachRunner(authCtx)
	require.NoError(t, err)
	require.NoError(t, wrongStream.Send(&scryv1.RunnerMessage{
		Payload: &scryv1.RunnerMessage_Hello{
			Hello: &scryv1.RunnerHello{RunnerId: "other-runner"},
		},
	}))
	_, err = wrongStream.Recv()
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	// Attach with matching runner_id.
	extStream, err := runnerAgent.AttachRunner(authCtx)
	require.NoError(t, err)
	require.NoError(t, extStream.Send(&scryv1.RunnerMessage{
		Payload: &scryv1.RunnerMessage_Hello{
			Hello: &scryv1.RunnerHello{
				RunnerId: "claude-ext",
				Name:     "External Claude Runner",
				Models:   []string{"claude-4"},
			},
		},
	}))

	// Give server a moment to register the runner.
	tuiAgent := scryv1.NewAgentServiceClient(tuiConn)
	tuiWS := scryv1.NewWorkspaceServiceClient(tuiConn)
	runnerWS := scryv1.NewWorkspaceServiceClient(runnerConn)

	wsWatch, err := tuiWS.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{WorkspaceId: "default"})
	require.NoError(t, err)
	_, err = wsWatch.Recv() // initial snapshot
	require.NoError(t, err)

	created, err := tuiAgent.CreateSession(ctx, &scryv1.CreateSessionRequest{
		WorkspaceId: "default",
		Title:       "external session",
		RunnerId:    "claude-ext",
	})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	// Retry SendPrompt briefly if AttachRunner hello hasn't finished registering yet.
	require.Eventually(t, func() bool {
		_, sendErr := tuiAgent.SendPrompt(ctx, &scryv1.SendPromptRequest{
			SessionId: sid,
			Text:      "show failing pods in prod",
		})
		return sendErr == nil
	}, 2*time.Second, 10*time.Millisecond)

	// External runner receives RunnerAssignTurn.
	daemonMsg, err := extStream.Recv()
	require.NoError(t, err)
	assign := daemonMsg.GetAssignTurn()
	require.NotNil(t, assign)
	assert.Equal(t, sid, assign.GetSessionId())
	assert.Equal(t, "show failing pods in prod", assign.GetPrompt())

	// External runner drives the workspace AND streams transcript events.
	_, err = runnerWS.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "default",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFaultsOnly{
				SetFaultsOnly: &scryv1.SetFaultsOnlyCommand{Enabled: true},
			},
		},
	})
	require.NoError(t, err)

	for _, ev := range []*scryv1.TranscriptEvent{
		{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_ToolCall{
				ToolCall: &scryv1.ToolCallEvent{
					CallId:        "c1",
					Name:          "workspace_dispatch",
					ArgumentsJson: `{"faults_only":true}`,
				},
			},
		},
		{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_ToolResult{
				ToolResult: &scryv1.ToolResultEvent{
					CallId: "c1",
					Name:   "workspace_dispatch",
					Output: "ok",
				},
			},
		},
		{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_AssistantDelta{
				AssistantDelta: &scryv1.AssistantDeltaEvent{Text: "Filtered to failing pods."},
			},
		},
		{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_AssistantDone{
				AssistantDone: &scryv1.AssistantDoneEvent{Text: "Filtered to failing pods.", StopReason: "end_turn"},
			},
		},
	} {
		require.NoError(t, extStream.Send(&scryv1.RunnerMessage{
			Payload: &scryv1.RunnerMessage_Event{Event: ev},
		}))
	}

	// TUI workspace watcher sees the faults_only update driven by external runner.
	wsEv, err := wsWatch.Recv()
	require.NoError(t, err)
	assert.True(t, wsEv.GetState().GetStack()[0].GetTable().GetFaultsOnly())

	// TUI transcript watcher sees tool call, tool result, delta, and done.
	txWatch, err := tuiAgent.WatchTranscript(ctx, &scryv1.WatchTranscriptRequest{SessionId: sid})
	require.NoError(t, err)

	var seenToolCall, seenToolResult, seenDelta, seenDone bool
	for !seenDone {
		ev, recvErr := txWatch.Recv()
		require.NoError(t, recvErr)
		switch ev.Event.(type) {
		case *scryv1.TranscriptEvent_ToolCall:
			seenToolCall = true
		case *scryv1.TranscriptEvent_ToolResult:
			seenToolResult = true
		case *scryv1.TranscriptEvent_AssistantDelta:
			seenDelta = true
		case *scryv1.TranscriptEvent_AssistantDone:
			seenDone = true
		}
	}
	assert.True(t, seenToolCall)
	assert.True(t, seenToolResult)
	assert.True(t, seenDelta)
	assert.True(t, seenDone)
}

type fakeMutator struct {
	calls atomic.Int32
}

func (m *fakeMutator) Mutate(_ context.Context, req *scryv1.MutateResourceRequest) (*scryv1.MutateResourceResponse, error) {
	m.calls.Add(1)
	return &scryv1.MutateResourceResponse{
		Ok:      true,
		Message: "mutated " + req.GetRef().GetCluster() + "/" + req.GetRef().GetName(),
	}, nil
}

func TestMutateResourceGatingAndFleetStatus(t *testing.T) {
	mut := &fakeMutator{}
	_, conn, _ := startBufconnServer(t, server.Options{
		EnvProvider: func() workspace.Env {
			return workspace.Env{
				ReadOnlyContexts: map[string]bool{
					"prod-ro": true,
				},
				ReachableContexts: map[string]bool{
					"prod-ro":     true,
					"dev-rw":      true,
					"offline-ctx": false,
				},
			}
		},
		Mutator: mut,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	fc := scryv1.NewFleetServiceClient(conn)

	// SetFleet and WatchFleetStatus.
	setResp, err := fc.SetFleet(ctx, &scryv1.SetFleetRequest{
		Selection: &scryv1.FleetSelection{
			Contexts: []string{"prod-ro", "dev-rw", "offline-ctx"},
			Primary:  "dev-rw",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "dev-rw", setResp.GetActive().GetPrimary())
	require.Len(t, setResp.GetClusters(), 3)

	// 1. Read-only context must be refused with PermissionDenied.
	_, err = fc.MutateResource(ctx, &scryv1.MutateResourceRequest{
		Ref:    &scryv1.ResourceRef{Cluster: "prod-ro", Namespace: "default", Name: "web-0"},
		Action: scryv1.MutationAction_MUTATION_ACTION_DELETE,
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	assert.Equal(t, int32(0), mut.calls.Load())

	// 2. Group row must be refused with FailedPrecondition.
	_, err = fc.MutateResource(ctx, &scryv1.MutateResourceRequest{
		Ref:    &scryv1.ResourceRef{Namespace: "default", Name: "web", Group: true},
		Action: scryv1.MutationAction_MUTATION_ACTION_DELETE,
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, int32(0), mut.calls.Load())

	// 3. Unreachable cluster must be refused with FailedPrecondition.
	_, err = fc.MutateResource(ctx, &scryv1.MutateResourceRequest{
		Ref:    &scryv1.ResourceRef{Cluster: "offline-ctx", Namespace: "default", Name: "web-0"},
		Action: scryv1.MutationAction_MUTATION_ACTION_RESTART,
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, int32(0), mut.calls.Load())

	// 4. Live writable cluster succeeds.
	resp, err := fc.MutateResource(ctx, &scryv1.MutateResourceRequest{
		Ref:    &scryv1.ResourceRef{Cluster: "dev-rw", Namespace: "default", Name: "web-0"},
		Action: scryv1.MutationAction_MUTATION_ACTION_DELETE,
	})
	require.NoError(t, err)
	assert.True(t, resp.GetOk())
	assert.Equal(t, "mutated dev-rw/web-0", resp.GetMessage())
	assert.Equal(t, int32(1), mut.calls.Load())
}

type fakeTerminalProvider struct{}

func (fakeTerminalProvider) Exec(
	_ context.Context,
	_ *scryv1.ExecStart,
	in <-chan *scryv1.ExecRequest,
	send func(*scryv1.ExecResponse) error,
) error {
	for msg := range in {
		if data := msg.GetStdinData(); len(data) > 0 {
			if err := send(&scryv1.ExecResponse{
				Payload: &scryv1.ExecResponse_StdoutData{StdoutData: data},
			}); err != nil {
				return err
			}
		}
		if msg.GetCloseStdin() {
			break
		}
	}
	return send(&scryv1.ExecResponse{
		Payload: &scryv1.ExecResponse_Exit{Exit: &scryv1.ExecExit{Code: 0}},
	})
}

func (fakeTerminalProvider) PortForward(
	_ context.Context,
	start *scryv1.PortForwardStart,
	in <-chan *scryv1.PortForwardRequest,
	send func(*scryv1.PortForwardResponse) error,
) error {
	if err := send(&scryv1.PortForwardResponse{
		Payload: &scryv1.PortForwardResponse_Ready{
			Ready: &scryv1.PortForwardReady{
				LocalPort:  start.GetLocalPort(),
				RemotePort: start.GetRemotePort(),
				Address:    "127.0.0.1",
			},
		},
	}); err != nil {
		return err
	}
	for msg := range in {
		if data := msg.GetData(); len(data) > 0 {
			if err := send(&scryv1.PortForwardResponse{
				Payload: &scryv1.PortForwardResponse_Data{Data: data},
			}); err != nil {
				return err
			}
		}
		if msg.GetCloseWrite() {
			break
		}
	}
	return send(&scryv1.PortForwardResponse{
		Payload: &scryv1.PortForwardResponse_Closed{Closed: &scryv1.PortForwardClosed{}},
	})
}

func TestTerminalExecAndPortForward(t *testing.T) {
	_, conn, _ := startBufconnServer(t, server.Options{
		ReadOnlyContexts: map[string]bool{"prod-ro": true},
		TerminalProvider: fakeTerminalProvider{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tc := scryv1.NewTerminalServiceClient(conn)

	// Exec on read-only cluster must be refused.
	roStream, err := tc.Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, roStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_Start{
			Start: &scryv1.ExecStart{
				Ref: &scryv1.ResourceRef{Cluster: "prod-ro", Namespace: "default", Name: "api-0"},
			},
		},
	}))
	_, err = roStream.Recv()
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	// Exec on writable cluster echoes stdin and exits 0.
	execStream, err := tc.Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_Start{
			Start: &scryv1.ExecStart{
				Ref:     &scryv1.ResourceRef{Cluster: "dev", Namespace: "default", Name: "api-0"},
				Command: []string{"/bin/sh"},
				Tty:     true,
				Stdin:   true,
			},
		},
	}))
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_StdinData{StdinData: []byte("hello\n")},
	}))
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_CloseStdin{CloseStdin: true},
	}))

	out, err := execStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, []byte("hello\n"), out.GetStdoutData())

	exitMsg, err := execStream.Recv()
	require.NoError(t, err)
	require.NotNil(t, exitMsg.GetExit())
	assert.Equal(t, int32(0), exitMsg.GetExit().GetCode())

	// PortForward echoes tunnel bytes and closes cleanly.
	pfStream, err := tc.PortForward(ctx)
	require.NoError(t, err)
	require.NoError(t, pfStream.Send(&scryv1.PortForwardRequest{
		Payload: &scryv1.PortForwardRequest_Start{
			Start: &scryv1.PortForwardStart{
				Ref:        &scryv1.ResourceRef{Cluster: "dev", Namespace: "default", Name: "api-0"},
				RemotePort: 8080,
				LocalPort:  18080,
			},
		},
	}))
	ready, err := pfStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, uint32(8080), ready.GetReady().GetRemotePort())

	require.NoError(t, pfStream.Send(&scryv1.PortForwardRequest{
		Payload: &scryv1.PortForwardRequest_Data{Data: []byte("ping")},
	}))
	require.NoError(t, pfStream.Send(&scryv1.PortForwardRequest{
		Payload: &scryv1.PortForwardRequest_CloseWrite{CloseWrite: true},
	}))

	pfData, err := pfStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, []byte("ping"), pfData.GetData())

	pfClosed, err := pfStream.Recv()
	require.NoError(t, err)
	require.NotNil(t, pfClosed.GetClosed())
}

func TestUDSTransportPermissionsStaleCleanupAndRPC(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sockdir")
	sockPath := filepath.Join(dir, "scry.sock")

	// Create a stale socket file by binding and immediately closing (unlink disabled via net.UnixListener.SetUnlinkOnClose(false)).
	require.NoError(t, os.MkdirAll(dir, 0o755))
	var lc net.ListenConfig
	staleLis, err := lc.Listen(context.Background(), "unix", sockPath)
	require.NoError(t, err)
	staleLis.(*net.UnixListener).SetUnlinkOnClose(false)
	require.NoError(t, staleLis.Close())

	// ListenUDS should detect the stale socket, clean it up, and bind with 0700 dir and 0600 socket.
	lis, err := server.ListenUDS(sockPath)
	require.NoError(t, err)
	defer func() { _ = lis.Close() }()

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	sockInfo, err := os.Lstat(sockPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), sockInfo.Mode().Perm())

	// A second ListenUDS while the first is active must fail with ErrSocketInUse.
	_, err = server.ListenUDS(sockPath)
	require.ErrorIs(t, err, server.ErrSocketInUse)

	// Serve gRPC over the real UDS and make an RPC (verifies Linux SO_PEERCRED).
	srv, err := server.New(server.Options{SessionDir: t.TempDir()})
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(lis) }()
	defer func() {
		srv.GracefulStop()
		<-done
	}()

	conn, err := server.DialUDS(sockPath)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ws := scryv1.NewWorkspaceServiceClient(conn)
	resp, err := ws.Dispatch(ctx, &scryv1.DispatchRequest{
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetWide{
				SetWide: &scryv1.SetWideCommand{Enabled: true},
			},
		},
	})
	require.NoError(t, err)
	assert.True(t, resp.GetState().GetStack()[0].GetTable().GetWide())
}

type blockingTurnRunner struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (*blockingTurnRunner) ID() string { return "blocking" }

//nolint:gocritic // The signature is that of Runner.
func (r *blockingTurnRunner) RunTurn(ctx context.Context, _ server.TurnRequest, _ server.TurnSink) error {
	r.once.Do(func() { close(r.started) })
	select {
	case <-r.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestIdleTimeoutResetsOnStreamsAndActiveTurns(t *testing.T) {
	runner := &blockingTurnRunner{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}

	const idleWindow = 120 * time.Millisecond
	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
		IdleTimeout:   idleWindow,
	})

	// 1. Open a stream immediately; idle timer must NOT fire while stream is active.
	streamCtx, cancelStream := context.WithCancel(context.Background())
	ws := scryv1.NewWorkspaceServiceClient(conn)
	watch, err := ws.WatchWorkspace(streamCtx, &scryv1.WatchWorkspaceRequest{})
	require.NoError(t, err)
	_, err = watch.Recv()
	require.NoError(t, err)

	select {
	case <-srv.IdleNotify():
		t.Fatal("idle timer fired while WatchWorkspace stream was active")
	case <-time.After(2 * idleWindow):
	}

	// 2. Start a detached agent turn and close the stream; idle timer must NOT fire while turn is active.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agent := scryv1.NewAgentServiceClient(conn)
	created, err := agent.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "bg"})
	require.NoError(t, err)
	_, err = agent.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: created.GetSession().GetSessionId(),
		Text:      "investigate",
	})
	require.NoError(t, err)
	<-runner.started

	cancelStream()
	// Drain stream closure so the server finishes the stream handler.
	_, _ = watch.Recv()

	select {
	case <-srv.IdleNotify():
		t.Fatal("idle timer fired while detached agent turn was active")
	case <-time.After(2 * idleWindow):
	}

	// 3. Complete the turn; idle timer should now fire promptly.
	close(runner.release)

	select {
	case <-srv.IdleNotify():
	case <-time.After(2 * time.Second):
		t.Fatal("expected idle timer to fire after all streams and turns ended")
	}
}

// An approval outlives its turn in the session log when the daemon is killed.
func TestApprovalOfDeadTurnIsRefused(t *testing.T) {
	dir := t.TempDir()
	store, err := sessionlog.NewStore(dir)
	require.NoError(t, err)
	_, err = store.Append("sess-ghost", sessionlog.EventApprovalRequested, sessionlog.ApprovalRequestedPayload{ApprovalID: "appr-ghost"})
	require.NoError(t, err)
	require.NoError(t, store.Close())

	srv, conn, _ := startBufconnServer(t, server.Options{SessionDir: dir})
	_, err = scryv1.NewAgentServiceClient(conn).ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId:  "sess-ghost",
		ApprovalId: "appr-ghost",
		Decision:   scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	snap, ok := srv.Sessions().Snapshot("sess-ghost")
	require.True(t, ok)
	assert.Nil(t, snap.PendingApproval)
}

func attachTestRunner(t *testing.T, c scryv1.AgentServiceClient, id string) (stream grpc.BidiStreamingClient[scryv1.RunnerMessage, scryv1.DaemonMessage], sid string) {
	t.Helper()
	stream, err := c.AttachRunner(t.Context())
	require.NoError(t, err)
	require.NoError(t, stream.Send(&scryv1.RunnerMessage{
		Payload: &scryv1.RunnerMessage_Hello{Hello: &scryv1.RunnerHello{RunnerId: id}},
	}))
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{RunnerId: id})
	require.NoError(t, err)
	sid = created.GetSession().GetSessionId()
	require.Eventually(t, func() bool {
		_, err := c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "first"})
		return err == nil
	}, 2*time.Second, 10*time.Millisecond)

	return stream, sid
}

// A runner may finish a turn after another took its place.
func TestLateEventsOfAReplacedTurnAreDropped(t *testing.T) {
	srv, conn, _ := startBufconnServer(t, server.Options{})
	c := scryv1.NewAgentServiceClient(conn)
	stream, sid := attachTestRunner(t, c, "ext")

	msg, err := stream.Recv()
	require.NoError(t, err)
	first := msg.GetAssignTurn().GetTurnId()
	require.NotEmpty(t, first)

	_, err = c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "second"})
	require.NoError(t, err)
	msg, err = stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, first, msg.GetCancelTurn().GetTurnId())
	msg, err = stream.Recv()
	require.NoError(t, err)
	second := msg.GetAssignTurn().GetTurnId()
	require.NotEqual(t, first, second)

	done := func(turnID, text string) {
		require.NoError(t, stream.Send(&scryv1.RunnerMessage{
			TurnId: turnID,
			Payload: &scryv1.RunnerMessage_Event{Event: &scryv1.TranscriptEvent{
				SessionId: sid,
				Event:     &scryv1.TranscriptEvent_AssistantDone{AssistantDone: &scryv1.AssistantDoneEvent{Text: text}},
			}},
		}))
	}
	delta := func(turnID, text string) {
		require.NoError(t, stream.Send(&scryv1.RunnerMessage{
			TurnId: turnID,
			Payload: &scryv1.RunnerMessage_Event{Event: &scryv1.TranscriptEvent{
				SessionId: sid,
				Event:     &scryv1.TranscriptEvent_AssistantDelta{AssistantDelta: &scryv1.AssistantDeltaEvent{Text: text}},
			}},
		}))
	}
	before, _ := srv.Sessions().Snapshot(sid)
	done(first, "late")
	delta(second, "still here")
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.LastSeq > before.LastSeq
	}, 2*time.Second, 5*time.Millisecond)
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.Equal(t, before.LastSeq+1, snap.LastSeq, "only the event of the current turn is logged")

	ask := func() error {
		_, err := c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "third", OnlyIfAsking: true})
		return err
	}
	require.ErrorContains(t, ask(), "busy")
	done(second, "done")
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.Status == sessionlog.StatusIdle && snap.Unread
	}, 2*time.Second, 5*time.Millisecond, "a finished turn leaves the session idle")
	require.Eventually(t, func() bool { return ask() == nil }, 2*time.Second, 10*time.Millisecond)
}

func TestApprovalAfterTheRunnerLeftIsRefused(t *testing.T) {
	srv, conn, _ := startBufconnServer(t, server.Options{})
	c := scryv1.NewAgentServiceClient(conn)
	stream, sid := attachTestRunner(t, c, "ext")
	msg, err := stream.Recv()
	require.NoError(t, err)
	require.NoError(t, stream.Send(&scryv1.RunnerMessage{
		TurnId: msg.GetAssignTurn().GetTurnId(),
		Payload: &scryv1.RunnerMessage_Event{Event: &scryv1.TranscriptEvent{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_ApprovalRequested{ApprovalRequested: &scryv1.ApprovalRequestedEvent{
				Approval: &scryv1.PendingApproval{ApprovalId: "a1", Summary: "scale"},
			}},
		}},
	}))
	pending := func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}
	require.Eventually(t, pending, 2*time.Second, 5*time.Millisecond)
	require.NoError(t, stream.CloseSend())
	require.Eventually(t, func() bool { return !pending() }, 2*time.Second, 5*time.Millisecond)

	_, err = c.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: sid, ApprovalId: "a1", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
	})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.Equal(t, sessionlog.StatusError, snap.Status, "the log says that the turn did not end well")
}

// trustRunner asks once per turn and reports the answer it got.
type trustRunner struct {
	mu      sync.Mutex
	trusted map[string]bool
	refuse  string // The cluster that can't be trusted.
	answer  chan scryv1.ApprovalDecision
}

func (*trustRunner) ID() string { return "trust" }

//nolint:gocritic // The signature is that of Runner.
func (r *trustRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	d, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{ApprovalID: "a1", Clusters: []string{"prod", "ops"}, CanTrust: true})
	r.answer <- d

	return err
}

func (r *trustRunner) SetAutoApprove(_, cluster string, on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on && cluster == r.refuse {
		return errors.New("read-only")
	}
	r.trusted[cluster] = on

	return nil
}

// The turn must not set the trust itself: it could do so after a revocation.
func TestTrustIsSetBeforeTheTurnGoesOn(t *testing.T) {
	r := &trustRunner{trusted: map[string]bool{}, answer: make(chan scryv1.ApprovalDecision, 1)}
	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: r})
	c := scryv1.NewAgentServiceClient(conn)
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()
	_, err = c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "scale"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}, 2*time.Second, 5*time.Millisecond)

	_, err = c.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: sid, ApprovalId: "a1", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT,
	})
	require.NoError(t, err)
	r.mu.Lock()
	assert.True(t, r.trusted["prod"])
	r.mu.Unlock()
	assert.Equal(t, scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE, <-r.answer)
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.ElementsMatch(t, []string{"prod", "ops"}, snap.AutoApproved)

	_, err = c.SetAutoApprove(t.Context(), &scryv1.SetAutoApproveRequest{SessionId: sid, Cluster: "prod"})
	require.NoError(t, err)
	r.mu.Lock()
	assert.False(t, r.trusted["prod"])
	r.mu.Unlock()
}

// An approval that is not in the log must not reach the runner.
func TestUnloggedApprovalIsDeniedToTheRunner(t *testing.T) {
	srv, conn, _ := startBufconnServer(t, server.Options{})
	c := scryv1.NewAgentServiceClient(conn)
	stream, sid := attachTestRunner(t, c, "ext")
	msg, err := stream.Recv()
	require.NoError(t, err)
	require.NoError(t, stream.Send(&scryv1.RunnerMessage{
		TurnId: msg.GetAssignTurn().GetTurnId(),
		Payload: &scryv1.RunnerMessage_Event{Event: &scryv1.TranscriptEvent{
			SessionId: sid,
			Event: &scryv1.TranscriptEvent_ApprovalRequested{ApprovalRequested: &scryv1.ApprovalRequestedEvent{
				Approval: &scryv1.PendingApproval{ApprovalId: "a1", Summary: "scale"},
			}},
		}},
	}))
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}, 2*time.Second, 5*time.Millisecond)
	require.NoError(t, srv.Sessions().Close())

	_, err = c.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: sid, ApprovalId: "a1", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE,
	})
	require.Equal(t, codes.Internal, status.Code(err))
	msg, err = stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, scryv1.ApprovalDecision_APPROVAL_DECISION_DENY, msg.GetApprovalResult().GetDecision())
}

// lateRunner fails its first turn only when told to, whatever was canceled. The
// second turn asks for approval.
type lateRunner struct {
	turns    atomic.Int32
	fail     chan struct{}
	returned chan struct{}
}

func (*lateRunner) ID() string { return "late" }

//nolint:gocritic // The signature is that of Runner.
func (r *lateRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	if r.turns.Add(1) == 1 {
		<-r.fail
		_, _ = sink.Append(sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{Status: sessionlog.StatusIdle})
		_, _ = sink.Append(sessionlog.EventToolResult, sessionlog.ToolResultPayload{CallID: "c1", Output: "scaled"})
		defer close(r.returned)
		return errors.New("late failure")
	}
	_, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{ApprovalID: "a2"})

	return err
}

func TestReplacedBuiltinTurnLeavesTheNewApprovalAlone(t *testing.T) {
	r := &lateRunner{fail: make(chan struct{}), returned: make(chan struct{})}
	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: r})
	c := scryv1.NewAgentServiceClient(conn)
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()
	prompt := func() {
		_, promptErr := c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "go"})
		require.NoError(t, promptErr)
	}
	prompt()
	require.Eventually(t, func() bool { return r.turns.Load() == 1 }, 2*time.Second, time.Millisecond)
	prompt()
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}, 2*time.Second, 5*time.Millisecond)
	before, _ := srv.Sessions().Snapshot(sid)

	close(r.fail)
	<-r.returned
	require.Never(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval == nil
	}, 100*time.Millisecond, 5*time.Millisecond)
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.Equal(t, before.LastSeq+1, snap.LastSeq, "what the old turn did is still logged")

	_, err = c.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: sid, ApprovalId: "a2", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_DENY,
	})
	require.NoError(t, err)
}

// closingRunner waits for its turn when the session closes, as the builtin
// runner does, and the turn logs something on its way out.
type closingRunner struct{ started, ended chan struct{} }

func (*closingRunner) ID() string { return "closing" }

//nolint:gocritic // The signature is that of Runner.
func (r *closingRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	defer close(r.ended)
	close(r.started)
	<-ctx.Done()
	_, err := sink.RequestApproval(context.Background(), sessionlog.ApprovalRequestedPayload{ApprovalID: "a1"})

	return err
}

func (r *closingRunner) CloseSession(string) { <-r.ended }

func TestCloseSessionDoesNotBlockItsTurn(t *testing.T) {
	r := &closingRunner{started: make(chan struct{}), ended: make(chan struct{})}
	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: r})
	c := scryv1.NewAgentServiceClient(conn)
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()
	_, err = c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "go"})
	require.NoError(t, err)
	<-r.started

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err = c.CloseSession(ctx, &scryv1.CloseSessionRequest{SessionId: sid})
	require.NoError(t, err)
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.True(t, snap.Closed)
	assert.Nil(t, snap.PendingApproval)
}

func TestTrustIsForAllClustersOrNone(t *testing.T) {
	r := &trustRunner{trusted: map[string]bool{}, refuse: "ops", answer: make(chan scryv1.ApprovalDecision, 1)}
	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: r})
	c := scryv1.NewAgentServiceClient(conn)
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()
	_, err = c.SendPrompt(t.Context(), &scryv1.SendPromptRequest{SessionId: sid, Text: "scale"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}, 2*time.Second, 5*time.Millisecond)

	_, err = c.ResolveApproval(t.Context(), &scryv1.ResolveApprovalRequest{
		SessionId: sid, ApprovalId: "a1", Decision: scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT,
	})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, scryv1.ApprovalDecision_APPROVAL_DECISION_DENY, <-r.answer)
	r.mu.Lock()
	assert.False(t, r.trusted["prod"])
	r.mu.Unlock()
	snap, _ := srv.Sessions().Snapshot(sid)
	assert.Empty(t, snap.AutoApproved)
	assert.Nil(t, snap.PendingApproval)
}

func TestTrustThatCannotBeLoggedIsNotSet(t *testing.T) {
	r := &trustRunner{trusted: map[string]bool{}, answer: make(chan scryv1.ApprovalDecision, 1)}
	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: r})
	c := scryv1.NewAgentServiceClient(conn)
	created, err := c.CreateSession(t.Context(), &scryv1.CreateSessionRequest{})
	require.NoError(t, err)
	require.NoError(t, srv.Sessions().Close())

	_, err = c.SetAutoApprove(t.Context(), &scryv1.SetAutoApproveRequest{
		SessionId: created.GetSession().GetSessionId(), Cluster: "prod", Approved: true,
	})
	require.Error(t, err)
	r.mu.Lock()
	defer r.mu.Unlock()
	assert.False(t, r.trusted["prod"])
}
