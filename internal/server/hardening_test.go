// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/discover"
	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFleetSyncSharedReconciliation(t *testing.T) {
	srv, conn, _ := startBufconnServer(t, server.Options{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsClient := scryv1.NewWorkspaceServiceClient(conn)
	fleetClient := scryv1.NewFleetServiceClient(conn)

	// Create a second workspace so we can verify cross-workspace sync.
	_, err := wsClient.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ws-b",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetNamespace{
				SetNamespace: &scryv1.SetNamespaceCommand{Namespace: "default"},
			},
		},
	})
	require.NoError(t, err)

	// 1. FleetService.SetFleet must update Server.FleetSelection AND all workspaces.
	_, err = fleetClient.SetFleet(ctx, &scryv1.SetFleetRequest{
		Selection: &scryv1.FleetSelection{
			Contexts: []string{"prod-us", "prod-eu"},
			Primary:  "prod-eu",
		},
	})
	require.NoError(t, err)

	assert.Equal(t, workspace.FleetSelection{
		Contexts: []string{"prod-us", "prod-eu"},
		Primary:  "prod-eu",
	}, srv.FleetSelection())
	assert.Equal(t, "prod-eu", srv.Workspace(server.DefaultWorkspaceID).Snapshot().Fleet.Primary)
	assert.Equal(t, []string{"prod-us", "prod-eu"}, srv.Workspace("ws-b").Snapshot().Fleet.Contexts)

	// 2. WorkspaceService.Dispatch(SetFleet) must reconcile Server.FleetSelection,
	// sync other workspaces, and broadcast to WatchFleetStatus.
	fleetStream, err := fleetClient.WatchFleetStatus(ctx, &scryv1.WatchFleetStatusRequest{
		IncludeInitial: true,
	})
	require.NoError(t, err)
	initialEv, err := fleetStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "prod-eu", initialEv.GetSelection().GetPrimary())

	_, err = wsClient.Dispatch(ctx, &scryv1.DispatchRequest{
		WorkspaceId: "ws-b",
		Command: &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFleet{
				SetFleet: &scryv1.SetFleetCommand{
					Selection: &scryv1.FleetSelection{
						Contexts: []string{"staging"},
						Primary:  "staging",
					},
				},
			},
		},
	})
	require.NoError(t, err)

	assert.Equal(t, workspace.FleetSelection{
		Contexts: []string{"staging"},
		Primary:  "staging",
	}, srv.FleetSelection())
	assert.Equal(t, "staging", srv.Workspace(server.DefaultWorkspaceID).Snapshot().Fleet.Primary)

	ev, err := fleetStream.Recv()
	require.NoError(t, err)
	assert.Equal(t, "staging", ev.GetSelection().GetPrimary())
	assert.Equal(t, []string{"staging"}, ev.GetSelection().GetContexts())
}

type noopTerminalProvider struct{}

func (noopTerminalProvider) Exec(context.Context, *scryv1.ExecStart, <-chan *scryv1.ExecRequest, func(*scryv1.ExecResponse) error) error {
	return nil
}

func (noopTerminalProvider) PortForward(context.Context, *scryv1.PortForwardStart, <-chan *scryv1.PortForwardRequest, func(*scryv1.PortForwardResponse) error) error {
	return nil
}

func TestTerminalCheckTargetGateRequiresCluster(t *testing.T) {
	_, conn, _ := startBufconnServer(t, server.Options{
		TerminalProvider: noopTerminalProvider{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	termClient := scryv1.NewTerminalServiceClient(conn)

	execStream, err := termClient.Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, execStream.Send(&scryv1.ExecRequest{
		Payload: &scryv1.ExecRequest_Start{
			Start: &scryv1.ExecStart{
				Ref: &scryv1.ResourceRef{Namespace: "default", Name: "web-0"},
			},
		},
	}))
	_, err = execStream.Recv()
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))

	pfStream, err := termClient.PortForward(ctx)
	require.NoError(t, err)
	require.NoError(t, pfStream.Send(&scryv1.PortForwardRequest{
		Payload: &scryv1.PortForwardRequest_Start{
			Start: &scryv1.PortForwardStart{
				Ref:        &scryv1.ResourceRef{Namespace: "default", Name: "web-0"},
				RemotePort: 8080,
			},
		},
	}))
	_, err = pfStream.Recv()
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestSendPromptWithoutRunnerReturnsFailedPrecondition(t *testing.T) {
	srv, conn, _ := startBufconnServer(t, server.Options{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "no-runner"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "hello",
	})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))

	snap, ok := srv.Sessions().Snapshot(sid)
	require.True(t, ok)
	assert.Zero(t, snap.PromptCount, "rejected prompt must not be appended")
}

// recordingConversation is a lightweight test double for agent.Conversation.
type recordingConversation struct {
	mu           sync.Mutex
	submits      []string
	submitEvents []string
	autoApproved map[string]bool
	subs         []func(agent.Event)
	onSubmit     func(text string, isEvent bool, emit func(agent.Event))
	canceled     atomic.Bool
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (c *recordingConversation) emit(ev agent.Event) {
	c.mu.Lock()
	subs := append([]func(agent.Event){}, c.subs...)
	c.mu.Unlock()
	for _, fn := range subs {
		fn(ev)
	}
}

func (c *recordingConversation) Submit(text string) error {
	c.mu.Lock()
	c.submits = append(c.submits, text)
	fn := c.onSubmit
	c.mu.Unlock()
	if fn != nil {
		go fn(text, false, c.emit)
	} else {
		go c.emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
	}
	return nil
}

func (c *recordingConversation) SubmitEvent(text string) error {
	c.mu.Lock()
	c.submitEvents = append(c.submitEvents, text)
	fn := c.onSubmit
	c.mu.Unlock()
	if fn != nil {
		go fn(text, true, c.emit)
	} else {
		go c.emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
	}
	return nil
}

func (c *recordingConversation) Cancel() { c.canceled.Store(true) }
func (*recordingConversation) Reset()    {}
func (*recordingConversation) Busy() bool {
	return false
}
func (*recordingConversation) Transcript() []agent.Entry { return nil }
func (c *recordingConversation) Subscribe(fn func(agent.Event)) func() {
	c.mu.Lock()
	c.subs = append(c.subs, fn)
	idx := len(c.subs) - 1
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		if idx < len(c.subs) {
			c.subs[idx] = func(agent.Event) {}
		}
		c.mu.Unlock()
	}
}
func (*recordingConversation) Info() agent.Info { return agent.Info{} }
func (c *recordingConversation) SetAutoApprove(ctxName string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.autoApproved == nil {
		c.autoApproved = make(map[string]bool)
	}
	c.autoApproved[ctxName] = on
	return nil
}
func (*recordingConversation) SetMode(agent.Mode) error          { return nil }
func (*recordingConversation) SetModel(agent.ModelOptions) error { return nil }
func (*recordingConversation) Close() error                      { return nil }

func TestWatchRPCsIdleTrackingAndCloseSessionCleanup(t *testing.T) {
	const idleWindow = 100 * time.Millisecond

	wm := watch.NewManager(&watch.Options{
		K8sEvents: stubK8sEventSource{},
	})
	t.Cleanup(wm.Close)

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Watches: wm,
		Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
			return &recordingConversation{}, nil
		},
	})

	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
		IdleTimeout:   idleWindow,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	s1Resp, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "s1"})
	require.NoError(t, err)
	s1 := s1Resp.GetSession().GetSessionId()

	s2Resp, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "s2"})
	require.NoError(t, err)
	s2 := s2Resp.GetSession().GetSessionId()

	w1, err := wm.Add(&watch.Spec{
		Label:     "w-s1",
		Kind:      watch.KindK8sEvent,
		Reason:    "OOMKilled",
		SessionID: s1,
		OnFire:    watch.ActionNotify,
	})
	require.NoError(t, err)
	w2, err := wm.Add(&watch.Spec{
		Label:     "w-s2",
		Kind:      watch.KindK8sEvent,
		Reason:    "BackOff",
		SessionID: s2,
		OnFire:    watch.ActionNotify,
	})
	require.NoError(t, err)

	// ListWatches with empty session_id returns both; with s1 returns only w1.
	allResp, err := agentClient.ListWatches(ctx, &scryv1.ListWatchesRequest{})
	require.NoError(t, err)
	require.Len(t, allResp.GetWatches(), 2)

	s1Watches, err := agentClient.ListWatches(ctx, &scryv1.ListWatchesRequest{SessionId: s1})
	require.NoError(t, err)
	require.Len(t, s1Watches.GetWatches(), 1)
	assert.Equal(t, w1, s1Watches.GetWatches()[0].GetId())

	// Active watches must keep the server from going idle.
	select {
	case <-srv.IdleNotify():
		t.Fatal("idle timer fired while watches were active")
	case <-time.After(2 * idleWindow):
	}

	// CloseSession(s1) cancels s1's watch while leaving s2's watch active.
	_, err = agentClient.CloseSession(ctx, &scryv1.CloseSessionRequest{SessionId: s1})
	require.NoError(t, err)
	remaining, err := agentClient.ListWatches(ctx, &scryv1.ListWatchesRequest{})
	require.NoError(t, err)
	require.Len(t, remaining.GetWatches(), 1)
	assert.Equal(t, w2, remaining.GetWatches()[0].GetId())

	// CancelWatch(w2) clears the last watch and allows the idle timer to fire.
	cancelResp, err := agentClient.CancelWatch(ctx, &scryv1.CancelWatchRequest{WatchId: w2})
	require.NoError(t, err)
	assert.True(t, cancelResp.GetCanceled())

	select {
	case <-srv.IdleNotify():
	case <-time.After(2 * time.Second):
		t.Fatal("expected idle timer to fire after all watches were canceled")
	}
}

func TestWatchFireSubmitEventQueueTriageAndActionNotify(t *testing.T) {
	releaseUserTurn := make(chan struct{})
	triageDone := make(chan struct{}, 1)

	conv := &recordingConversation{}
	conv.onSubmit = func(_ string, isEvent bool, emit func(agent.Event)) {
		if !isEvent {
			<-releaseUserTurn
			emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
			return
		}
		emit(agent.Event{Kind: agent.EventEntryAdded, Entry: agent.Entry{Kind: agent.EntryAssistant, Text: "triaged"}})
		emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
		select {
		case triageDone <- struct{}{}:
		default:
		}
	}

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
			return conv, nil
		},
	})
	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "watch-safety"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "user question",
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		conv.mu.Lock()
		defer conv.mu.Unlock()
		return len(conv.submits) == 1
	}, 2*time.Second, 10*time.Millisecond)

	close(releaseUserTurn)
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.Status == sessionlog.StatusIdle && snap.Unread
	}, 2*time.Second, 10*time.Millisecond)

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "watch fired synthetic event",
		IsEvent:   true,
	})
	require.NoError(t, err)

	select {
	case <-triageDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event turn")
	}

	conv.mu.Lock()
	assert.Equal(t, []string{"user question"}, conv.submits, "Submit must only be called for user prompts")
	assert.Equal(t, []string{"watch fired synthetic event"}, conv.submitEvents, "IsEvent=true must call SubmitEvent")
	conv.mu.Unlock()
}

type triggerableEventSource struct {
	ch chan watch.K8sEvent
}

func (s *triggerableEventSource) Subscribe(ctx context.Context, _ *watch.Spec) (<-chan watch.K8sEvent, error) {
	out := make(chan watch.K8sEvent, 4)
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-s.ch:
				out <- ev
			}
		}
	}()
	return out, nil
}

func TestWatchFireQueuedTriageAndActionNotifyEventNotice(t *testing.T) {
	releaseUser := make(chan struct{})
	triageDone := make(chan struct{})
	conv := &recordingConversation{}
	conv.onSubmit = func(_ string, isEvent bool, emit func(agent.Event)) {
		if !isEvent {
			<-releaseUser
			emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
			return
		}
		emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
		close(triageDone)
	}

	var handlerMu sync.Mutex
	var handler func(watch.FireEvent)

	src := &triggerableEventSource{ch: make(chan watch.K8sEvent, 4)}
	wm := watch.NewManager(&watch.Options{
		K8sEvents: src,
		OnFire: func(ev watch.FireEvent) {
			handlerMu.Lock()
			fn := handler
			handlerMu.Unlock()
			if fn != nil {
				fn(ev)
			}
		},
	})
	t.Cleanup(wm.Close)

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Watches: wm,
		Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
			return conv, nil
		},
	})
	// Intercept SetWatchFireHandler by wrapping runner? Server binds directly via
	// BuiltinRunner.SetWatchFireHandler, which is used when BuiltinRunner owns wm.
	// Here let's let BuiltinRunner own wm or forward via a small wrapper:
	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})
	// Re-bind our manager's OnFire to invoke Server's handler via runner's internal handler.
	// Even simpler: use a custom WatchFireForwarder on BuiltinRunner by using BuiltinRunner's own manager?
	// We can call runner's registered handler indirectly via a second test helper:
	_ = handler
	_ = srv
	_ = conn

	// Test using a runner with a custom K8sEventSource via watch.Manager created inside a wrapper.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create a Server with a custom Runner that implements watchFireBinder so we can fire events directly.
	var boundHandler func(watch.FireEvent)
	wrapped := &watchFireForwarder{
		BuiltinRunner: runner,
		onBind: func(fn func(watch.FireEvent)) {
			boundHandler = fn
		},
	}
	srv2, conn2, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: wrapped,
	})
	require.NotNil(t, boundHandler)

	agentClient := scryv1.NewAgentServiceClient(conn2)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "queue-test"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	// Start active user turn.
	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "user active turn",
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		conv.mu.Lock()
		defer conv.mu.Unlock()
		return len(conv.submits) == 1
	}, 2*time.Second, 10*time.Millisecond)

	// 1. Fire ActionNotify while user turn is running -> emits EventNotice, does not cancel user turn.
	boundHandler(watch.FireEvent{
		ID:        "w-notify",
		Label:     "oom-watch",
		Reason:    "OOMKilled",
		Action:    watch.ActionNotify,
		SessionID: sid,
	})
	assert.False(t, conv.canceled.Load(), "ActionNotify must not cancel active turn")

	// 2. Fire ActionTriage while user turn is running -> must queue, NOT preempt!
	boundHandler(watch.FireEvent{
		ID:        "w-triage",
		Label:     "crash-watch",
		Reason:    "CrashLoopBackOff",
		Action:    watch.ActionTriage,
		SessionID: sid,
	})
	assert.False(t, conv.canceled.Load(), "ActionTriage must queue rather than preempt active user turn")
	conv.mu.Lock()
	assert.Empty(t, conv.submitEvents, "queued triage must not start until active turn completes")
	conv.mu.Unlock()

	// Release user turn; queued triage should now run via SubmitEvent.
	close(releaseUser)
	select {
	case <-triageDone:
	case <-time.After(2 * time.Second):
		t.Fatal("queued watch triage did not run after active user turn finished")
	}

	conv.mu.Lock()
	require.Len(t, conv.submitEvents, 1)
	assert.Contains(t, conv.submitEvents[0], "crash-watch")
	conv.mu.Unlock()

	// Verify ActionNotify persisted EventNotice (not EventAssistantDone).
	events, err := srv2.Sessions().ReadSince(sid, 0)
	require.NoError(t, err)
	var foundNotice bool
	for _, ev := range events {
		if ev.Kind == sessionlog.EventNotice {
			var p sessionlog.NoticePayload
			require.NoError(t, ev.UnmarshalPayload(&p))
			if assert.Contains(t, p.Text, "oom-watch") {
				foundNotice = true
			}
		}
	}
	assert.True(t, foundNotice, "expected EventNotice for ActionNotify watch")
}

type watchFireForwarder struct {
	*server.BuiltinRunner
	onBind func(func(watch.FireEvent))
}

func (w *watchFireForwarder) SetWatchFireHandler(fn func(watch.FireEvent)) {
	w.BuiltinRunner.SetWatchFireHandler(fn)
	if w.onBind != nil {
		w.onBind(fn)
	}
}

func TestMarkReadAndSetAutoApproveRPCs(t *testing.T) {
	conv := &recordingConversation{}
	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		ReadOnly: func(ctxName string) bool { return ctxName == "prod-ro" },
		Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
			return conv, nil
		},
	})

	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "read-trust"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	// Complete a turn -> Unread becomes true.
	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "ping",
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.Status == sessionlog.StatusIdle && snap.Unread
	}, 2*time.Second, 10*time.Millisecond)

	// MarkRead clears Unread.
	mrResp, err := agentClient.MarkRead(ctx, &scryv1.MarkReadRequest{SessionId: sid})
	require.NoError(t, err)
	assert.False(t, mrResp.GetSession().GetUnread())

	// SetAutoApprove rejects read-only cluster.
	_, err = agentClient.SetAutoApprove(ctx, &scryv1.SetAutoApproveRequest{
		SessionId: sid,
		Cluster:   "prod-ro",
		Approved:  true,
	})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))

	// SetAutoApprove enables and disables writable cluster.
	aaResp, err := agentClient.SetAutoApprove(ctx, &scryv1.SetAutoApproveRequest{
		SessionId: sid,
		Cluster:   "staging",
		Approved:  true,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"staging"}, aaResp.GetSession().GetAutoApproved())

	aaOffResp, err := agentClient.SetAutoApprove(ctx, &scryv1.SetAutoApproveRequest{
		SessionId: sid,
		Cluster:   "staging",
		Approved:  false,
	})
	require.NoError(t, err)
	assert.Empty(t, aaOffResp.GetSession().GetAutoApproved())
}

func TestZeroConfigDiscoveryAndConfigErrAndLightModel(t *testing.T) {
	t.Run("discovers candidate and wires LightModel", func(t *testing.T) {
		var gotDeps agent.Deps
		runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
			DiscoverFind: func(context.Context) []discover.Candidate {
				return []discover.Candidate{{
					ID:     discover.Anthropic,
					Label:  "Anthropic",
					Via:    "ANTHROPIC_API_KEY",
					Config: config.Agent{Provider: config.AgentProviderAnthropic, APIKeyEnv: "ANTHROPIC_API_KEY"}, //nolint:gosec // The name of a variable, not a key.
				}}
			},
			DiscoverResolve: func(_ context.Context, _ *discover.Candidate, _ bool) (discover.Choice, error) {
				return discover.Choice{Model: "claude-sonnet-4-5"}, nil
			},
			Opener: func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
				gotDeps = d
				return &recordingConversation{}, nil
			},
		})

		err := runner.RunTurn(context.Background(), server.TurnRequest{
			SessionID: "s-disc",
			Prompt:    "hello",
		}, nil)
		require.NoError(t, err)
		require.NotNil(t, gotDeps.Config)
		assert.Equal(t, config.AgentProviderAnthropic, gotDeps.Config.Provider)
		assert.Equal(t, "claude-sonnet-4-5", gotDeps.Config.Model)
		assert.NotNil(t, gotDeps.LightModel, "expected LightModel to be wired for auto-mode gatekeeper")
	})

	t.Run("surfaces ConfigErr explicitly", func(t *testing.T) {
		cfgErr := errors.New("invalid agent provider in config.yaml")
		runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
			ConfigErr: cfgErr,
			Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
				t.Fatal("opener must not be called when ConfigErr is set")
				return nil, nil
			},
		})

		err := runner.RunTurn(context.Background(), server.TurnRequest{
			SessionID: "s-err",
			Prompt:    "hello",
		}, nil)
		require.ErrorIs(t, err, cfgErr)
	})
}

func TestStopTurnDeduplicatesIdleAndClearsPendingApproval(t *testing.T) {
	started := make(chan struct{})
	runner := &blockingApprovalRunner{started: started}

	srv, conn, _ := startBufconnServer(t, server.Options{
		BuiltinRunner: runner,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "stop-dedup"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId: sid,
		Text:      "scale it",
	})
	require.NoError(t, err)
	<-started

	// Wait for pending approval to be recorded.
	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.PendingApproval != nil
	}, 2*time.Second, 10*time.Millisecond)

	stopResp, err := agentClient.StopTurn(ctx, &scryv1.StopTurnRequest{SessionId: sid})
	require.NoError(t, err)
	assert.True(t, stopResp.GetStopped())

	// Give the canceled goroutine time to exit and ensure no duplicate StatusIdle is appended.
	time.Sleep(50 * time.Millisecond)

	snap, ok := srv.Sessions().Snapshot(sid)
	require.True(t, ok)
	assert.Equal(t, sessionlog.StatusIdle, snap.Status)
	assert.Nil(t, snap.PendingApproval, "StopTurn must clear PendingApproval")

	events, err := srv.Sessions().ReadSince(sid, 0)
	require.NoError(t, err)
	idleCount := 0
	for _, ev := range events {
		if ev.Kind == sessionlog.EventStatusChanged {
			var p sessionlog.StatusChangedPayload
			require.NoError(t, ev.UnmarshalPayload(&p))
			if p.Status == sessionlog.StatusIdle {
				idleCount++
			}
		}
	}
	assert.Equal(t, 1, idleCount, "StopTurn must emit exactly one StatusIdle event")
}

type blockingApprovalRunner struct {
	started chan struct{}
}

func (*blockingApprovalRunner) ID() string { return "blocking-approval" }

//nolint:gocritic // The signature is that of Runner.
func (r *blockingApprovalRunner) RunTurn(ctx context.Context, _ server.TurnRequest, sink server.TurnSink) error {
	close(r.started)
	_, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{
		Summary: "scale deploy/api",
		Verb:    "scale",
		Object:  "deploy/api",
		Reason:  "auto-mode gatekeeper",
	})
	return err
}

func TestAssistantTextResetOnToolCallBoundaryAndEntryNotice(t *testing.T) {
	conv := &recordingConversation{}
	conv.onSubmit = func(_ string, _ bool, emit func(agent.Event)) {
		emit(agent.Event{Kind: agent.EventEntryAdded, Entry: agent.Entry{ID: 1, Kind: agent.EntryAssistant, Text: "Checking pods..."}})
		emit(agent.Event{Kind: agent.EventEntryAdded, Entry: agent.Entry{
			ID:   2,
			Kind: agent.EntryTool,
			Tool: &agent.ToolActivity{CallID: "c1", Tool: "list_pods", Status: agent.ToolRunning},
		}})
		emit(agent.Event{Kind: agent.EventEntryUpdated, Entry: agent.Entry{
			ID:   2,
			Kind: agent.EntryTool,
			Tool: &agent.ToolActivity{CallID: "c1", Tool: "list_pods", Status: agent.ToolDone, Detail: "2 pods"},
		}})
		emit(agent.Event{Kind: agent.EventEntryAdded, Entry: agent.Entry{ID: 3, Kind: agent.EntryNotice, Text: "max steps reached"}})
		emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopMaxSteps})
	}

	runner := server.NewBuiltinRunner(server.BuiltinRunnerOptions{
		Opener: func(context.Context, agent.Deps) (agent.Conversation, error) {
			return conv, nil
		},
	})

	srv, conn, _ := startBufconnServer(t, server.Options{BuiltinRunner: runner})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	agentClient := scryv1.NewAgentServiceClient(conn)
	created, err := agentClient.CreateSession(ctx, &scryv1.CreateSessionRequest{Title: "reset-text"})
	require.NoError(t, err)
	sid := created.GetSession().GetSessionId()

	_, err = agentClient.SendPrompt(ctx, &scryv1.SendPromptRequest{SessionId: sid, Text: "check"})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		snap, _ := srv.Sessions().Snapshot(sid)
		return snap.Status == sessionlog.StatusIdle && snap.Unread
	}, 2*time.Second, 10*time.Millisecond)

	events, err := srv.Sessions().ReadSince(sid, 0)
	require.NoError(t, err)

	var foundNotice bool
	var doneText string
	var foundDone bool
	for _, ev := range events {
		switch ev.Kind {
		case sessionlog.EventNotice:
			var p sessionlog.NoticePayload
			require.NoError(t, ev.UnmarshalPayload(&p))
			assert.Equal(t, "max steps reached", p.Text)
			foundNotice = true
		case sessionlog.EventAssistantDone:
			var p sessionlog.AssistantDonePayload
			require.NoError(t, ev.UnmarshalPayload(&p))
			doneText = p.Text
			foundDone = true
		}
	}
	assert.True(t, foundNotice, "expected EventNotice for agent.EntryNotice")
	assert.True(t, foundDone, "expected EventAssistantDone")
	assert.Empty(t, doneText, "AssistantDone must not duplicate pre-tool assistant text")
}

func TestBroadcastFleetStatusConcurrentCancelNoPanic(t *testing.T) {
	_, conn, _ := startBufconnServer(t, server.Options{})
	fleetClient := scryv1.NewFleetServiceClient(conn)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 15 {
				wctx, cancel := context.WithCancel(context.Background())
				stream, err := fleetClient.WatchFleetStatus(wctx, &scryv1.WatchFleetStatusRequest{IncludeInitial: true})
				if err == nil {
					_, _ = stream.Recv()
				}
				cancel()
			}
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := range 30 {
		primary := "prod-a"
		if i%2 == 1 {
			primary = "prod-b"
		}
		_, err := fleetClient.SetFleet(ctx, &scryv1.SetFleetRequest{
			Selection: &scryv1.FleetSelection{
				Contexts: []string{"prod-a", "prod-b"},
				Primary:  primary,
			},
		})
		require.NoError(t, err)
	}
	wg.Wait()
}

func TestCodecNewFieldsRoundTrip(t *testing.T) {
	// 1. All 4 new capabilities.
	st := workspace.State{
		Stack: []workspace.ViewState{
			workspace.TableView{
				GVR:        *client.NewGVR("v1/pods"),
				Filter:     "api",
				MarkedRefs: []client.ResourceRef{{Cluster: "prod", Namespace: "default", Name: "p1"}},
			},
		},
	}
	caps := workspace.Capabilities(st, workspace.Env{})
	pbCaps := server.CapabilitySetToProto(caps)
	assert.Contains(t, pbCaps.GetAllowed(), scryv1.Capability_CAPABILITY_CLEAR_FILTER)
	assert.Contains(t, pbCaps.GetAllowed(), scryv1.Capability_CAPABILITY_CLEAR_MARKS)
	assert.Contains(t, pbCaps.GetAllowed(), scryv1.Capability_CAPABILITY_SET_DRAWER)
	assert.Contains(t, pbCaps.GetAllowed(), scryv1.Capability_CAPABILITY_SELECT_AGENT)

	// 2. DetailView.GVR and LogView.GVR.
	dv := workspace.DetailView{
		Kind: workspace.DetailDescribe,
		Ref:  client.ResourceRef{Cluster: "prod", Namespace: "app", Name: "api"},
		GVR:  *client.NewGVR("apps/v1/deployments"),
	}
	dvRound, err := server.ViewStateFromProto(server.ViewStateToProto(dv))
	require.NoError(t, err)
	assert.Equal(t, dv, dvRound)

	lv := workspace.LogView{
		Ref:    client.ResourceRef{Cluster: "prod", Namespace: "app", Name: "db"},
		GVR:    *client.NewGVR("apps/v1/statefulsets"),
		Filter: "error",
		Follow: true,
	}
	lvRound, err := server.ViewStateFromProto(server.ViewStateToProto(lv))
	require.NoError(t, err)
	assert.Equal(t, lv, lvRound)

	// 3. OpenLogs.Filter.
	cmd, err := server.WorkspaceCommandFromProto(&scryv1.WorkspaceCommand{
		Command: &scryv1.WorkspaceCommand_OpenLogs{
			OpenLogs: &scryv1.OpenLogsCommand{
				Ref:    &scryv1.ResourceRef{Cluster: "prod", Namespace: "app", Name: "api"},
				Filter: "timeout",
				Follow: true,
			},
		},
	})
	require.NoError(t, err)
	openLogs, ok := cmd.(workspace.OpenLogs)
	require.True(t, ok)
	assert.Equal(t, "timeout", openLogs.Filter)

	// 4. PendingApproval.{Verb, Object, Reason} & SessionSnapshot.{WritesEnabled, Provider, AutoApproved}.
	snap := sessionlog.SessionSnapshot{
		ID:            "s1",
		WritesEnabled: true,
		Provider:      "anthropic",
		AutoApproved:  []string{"staging"},
		PendingApproval: &sessionlog.PendingApproval{
			ApprovalID: "a1",
			Summary:    "scale deploy/api",
			Verb:       "scale",
			Object:     "deploy/api",
			Reason:     "high blast radius",
		},
	}
	pbSnap := server.SessionSnapshotToProto(&snap)
	assert.True(t, pbSnap.GetWritesEnabled())
	assert.Equal(t, "anthropic", pbSnap.GetProvider())
	assert.Equal(t, []string{"staging"}, pbSnap.GetAutoApproved())
	assert.Equal(t, "scale", pbSnap.GetPendingApproval().GetVerb())
	assert.Equal(t, "deploy/api", pbSnap.GetPendingApproval().GetObject())
	assert.Equal(t, "high blast radius", pbSnap.GetPendingApproval().GetReason())

	// 5. UserPrompt.IsEvent & NoticeEvent round-trip.
	upEv := &sessionlog.Event{
		Seq:       1,
		SessionID: "s1",
		Kind:      sessionlog.EventUserPrompt,
		Payload:   []byte(`{"text":"watch fired","isEvent":true}`),
	}
	pbUp, err := server.TranscriptEventToProto(upEv)
	require.NoError(t, err)
	assert.True(t, pbUp.GetUserPrompt().GetIsEvent())
	kind, payload, err := server.TranscriptEventFromProto(pbUp)
	require.NoError(t, err)
	assert.Equal(t, sessionlog.EventUserPrompt, kind)
	assert.True(t, payload.(sessionlog.UserPromptPayload).IsEvent)

	noticeEv := &sessionlog.Event{
		Seq:       2,
		SessionID: "s1",
		Kind:      sessionlog.EventNotice,
		Payload:   []byte(`{"level":"warn","text":"context full"}`),
	}
	pbNotice, err := server.TranscriptEventToProto(noticeEv)
	require.NoError(t, err)
	assert.Equal(t, "warn", pbNotice.GetNotice().GetLevel())
	assert.Equal(t, "context full", pbNotice.GetNotice().GetText())
	kind, payload, err = server.TranscriptEventFromProto(pbNotice)
	require.NoError(t, err)
	assert.Equal(t, sessionlog.EventNotice, kind)
	assert.Equal(t, sessionlog.NoticePayload{Level: "warn", Text: "context full"}, payload)

	// 6. WatchInfoToProto.
	now := time.Now().UTC().Truncate(time.Second)
	pbW := server.WatchInfoToProto(&watch.WatchInfo{
		ID:        "w-1",
		SessionID: "s1",
		Label:     "oom",
		Kind:      watch.KindK8sEvent,
		Cluster:   "prod",
		Namespace: "payments",
		Resource:  "pods",
		OnFire:    watch.ActionTriage,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	})
	assert.Equal(t, "w-1", pbW.GetId())
	assert.Equal(t, "s1", pbW.GetSessionId())
	assert.Equal(t, "triage", pbW.GetAction())
	assert.Equal(t, now, pbW.GetCreatedAt().AsTime())
	assert.Equal(t, now.Add(time.Hour), pbW.GetExpiresAt().AsTime())
}
