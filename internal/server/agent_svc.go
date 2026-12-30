// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/fraser-isbester/scry/internal/workspace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	metaAuthorization = "authorization"
	metaRunnerToken   = "x-scry-runner-token"
	bearerPrefix      = "Bearer "
)

// TurnRequest carries the prompt and workspace snapshot for an in-process Runner.
type TurnRequest struct {
	SessionID      string
	WorkspaceID    string
	Prompt         string
	WorkspaceState workspace.State
	Mode           string
	Model          string
	IsEvent        bool
}

// TurnSink allows an in-process Runner to persist durable transcript events,
// block on durable tool approvals, and dispatch workspace commands.
type TurnSink interface {
	Append(kind sessionlog.EventKind, payload any) (sessionlog.Event, error)
	RequestApproval(ctx context.Context, req sessionlog.ApprovalRequestedPayload) (scryv1.ApprovalDecision, error)
	DispatchWorkspace(cmd workspace.Command) (workspace.State, error)
	WorkspaceStore() *workspace.Store
}

// Runner executes agent turns in-process inside the Server.
type Runner interface {
	ID() string
	RunTurn(ctx context.Context, req TurnRequest, sink TurnSink) error
}

type sessionCloser interface {
	CloseSession(sessionID string)
}

type watchFireBinder interface {
	SetWatchFireHandler(func(watch.FireEvent))
}

type watchProvider interface {
	Watches() *watch.Manager
}

type autoApprover interface {
	SetAutoApprove(sessionID, cluster string, approved bool) error
}

type queuedTurn struct {
	prompt  string
	isEvent bool
}

type agentSessionMeta struct {
	workspaceID string
	runnerID    string
}

type approvalWaiter struct {
	approvalID string
	ch         chan scryv1.ApprovalDecision
}

type activeTurn struct {
	id        string
	sessionID string
	ext       *attachedRunner // Nil for the builtin runner.
	cancel    context.CancelFunc

	mu     sync.Mutex
	waiter *approvalWaiter
	done   bool
}

type attachedRunner struct {
	id           string
	name         string
	models       []string
	capabilities []string
	out          chan *scryv1.DaemonMessage
	done         chan struct{}
	once         sync.Once // Closes done.
}

// send queues a message, and tells whether the runner is there to take it. It
// never blocks, as callers hold the lock of a session. A runner that lets its
// queue fill up is detached: it could miss that it has to stop.
func (r *attachedRunner) send(msg *scryv1.DaemonMessage) bool {
	if r.left() { // With room in out as well, the select picks either.
		return false
	}
	select {
	case r.out <- msg:
		return true
	default:
		slog.Warn("Detaching an agent runner that does not read its messages", slogs.ID, r.id)
		r.detach()
		return false
	}
}

func (r *attachedRunner) detach() {
	r.once.Do(func() { close(r.done) })
}

func (r *attachedRunner) left() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

type agentService struct {
	scryv1.UnimplementedAgentServiceServer
	srv *Server
}

func (a *agentService) CreateSession(_ context.Context, req *scryv1.CreateSessionRequest) (*scryv1.CreateSessionResponse, error) {
	sessionID := newRandomID("sess")
	wsID := req.GetWorkspaceId()
	if wsID == "" {
		wsID = DefaultWorkspaceID
	}
	mode := AgentModeFromProto(req.GetMode())
	if mode == "" {
		mode = modeSafety
	}

	writesEnabled := true
	if a.srv.builtinRunner != nil {
		if br, ok := a.srv.builtinRunner.(*BuiltinRunner); ok && br.opts.Config != nil && !br.opts.Config.WritesEnabled() {
			writesEnabled = false
		}
	}

	_, err := a.srv.sessions.Append(sessionID, sessionlog.EventSessionCreated, sessionlog.SessionCreatedPayload{
		Title:         req.GetTitle(),
		Mode:          mode,
		Model:         req.GetModel(),
		Runner:        req.GetRunnerId(),
		WritesEnabled: writesEnabled,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create session: %v", err)
	}

	a.srv.agentMu.Lock()
	a.srv.sessionMeta[sessionID] = &agentSessionMeta{
		workspaceID: wsID,
		runnerID:    req.GetRunnerId(),
	}
	a.srv.agentMu.Unlock()

	snap, _ := a.srv.sessions.Snapshot(sessionID)

	return &scryv1.CreateSessionResponse{
		Session: SessionSnapshotToProto(&snap),
	}, nil
}

func (a *agentService) CloseSession(_ context.Context, req *scryv1.CloseSessionRequest) (*scryv1.CloseSessionResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	if _, ok := a.srv.sessions.Snapshot(sessionID); !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}

	if err := a.srv.markClosed(sessionID); err != nil {
		return nil, status.Errorf(codes.Internal, "close session: %v", err)
	}
	// Without the lock of the session: this waits for the turn, and the turn may
	// be waiting for the lock to log something.
	if closer, ok := a.srv.builtinRunner.(sessionCloser); ok {
		closer.CloseSession(sessionID)
	}
	if mgr := a.srv.watchManager(); mgr != nil {
		ww := mgr.List()
		for i := range ww {
			if ww[i].SessionID == sessionID {
				mgr.Cancel(ww[i].ID)
			}
		}
	}
	a.srv.rearmIdleTimer()

	snap, _ := a.srv.sessions.Snapshot(sessionID)

	return &scryv1.CloseSessionResponse{
		Session: SessionSnapshotToProto(&snap),
	}, nil
}

// markClosed stops the turn of a session, and keeps new ones from starting.
func (s *Server) markClosed(sessionID string) error {
	defer s.lockSession(sessionID)()
	s.agentMu.Lock()
	delete(s.pendingTriage, sessionID)
	s.agentMu.Unlock()

	s.stopSessionTurn(sessionID)
	_, err := s.sessions.Append(sessionID, sessionlog.EventSessionClosed, sessionlog.SessionClosedPayload{
		Reason: "closed by client",
	})

	return err
}

func (a *agentService) SendPrompt(_ context.Context, req *scryv1.SendPromptRequest) (*scryv1.SendPromptResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	if req.GetText() == "" {
		return nil, status.Error(codes.InvalidArgument, "prompt text must not be empty")
	}
	defer a.srv.lockSession(sessionID)()
	snap, ok := a.srv.sessions.Snapshot(sessionID)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}
	if snap.Closed {
		return nil, status.Errorf(codes.FailedPrecondition, "session %q is closed", sessionID)
	}
	if req.GetOnlyIfAsking() {
		if reason := a.srv.notAsking(&snap); reason != "" {
			return nil, status.Error(codes.FailedPrecondition, reason)
		}
	}

	wsID, runnerID := a.srv.resolveSessionMeta(sessionID, req.GetWorkspaceId())
	ext, builtin, err := a.srv.selectRunner(runnerID)
	if err != nil {
		return nil, err
	}
	if ext == nil && builtin == nil {
		return nil, status.Error(codes.FailedPrecondition, "no agent runner configured")
	}

	ev, err := a.srv.sessions.Append(sessionID, sessionlog.EventUserPrompt, sessionlog.UserPromptPayload{
		Text:      req.GetText(),
		PromptGen: snap.PromptGen + 1,
		IsEvent:   req.GetIsEvent(),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "append user prompt: %v", err)
	}

	a.srv.dispatchTurn(sessionID, wsID, req.GetText(), req.GetIsEvent(), &snap, ext, builtin)

	return &scryv1.SendPromptResponse{Seq: ev.Seq}, nil
}

func (a *agentService) StopTurn(_ context.Context, req *scryv1.StopTurnRequest) (*scryv1.StopTurnResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	snap, ok := a.srv.sessions.Snapshot(sessionID)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}

	defer a.srv.lockSession(sessionID)()
	stopped := a.srv.stopSessionTurn(sessionID)
	if stopped || snap.PendingApproval != nil || snap.Status != sessionlog.StatusIdle {
		_, _ = a.srv.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: sessionlog.StatusIdle,
		})
	}

	return &scryv1.StopTurnResponse{Stopped: stopped}, nil
}

func (a *agentService) ResolveApproval(_ context.Context, req *scryv1.ResolveApprovalRequest) (*scryv1.ResolveApprovalResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	decStr, err := ApprovalDecisionFromProto(req.GetDecision())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}

	defer a.srv.lockSession(sessionID)()

	snap, ok := a.srv.sessions.Snapshot(sessionID)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}
	if snap.PendingApproval == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "session %q has no pending approval", sessionID)
	}
	approvalID := req.GetApprovalId()
	if approvalID == "" {
		approvalID = snap.PendingApproval.ApprovalID
	} else if snap.PendingApproval.ApprovalID != approvalID {
		return nil, status.Errorf(codes.FailedPrecondition, "approval %q does not match pending approval %q", approvalID, snap.PendingApproval.ApprovalID)
	}

	claim := a.srv.claimApproval(sessionID, approvalID)
	if claim == nil {
		// The daemon restarted, or the turn died. Saying "approved" would claim a
		// change that nothing is left to make.
		if !a.srv.hasActiveTurn(sessionID) {
			_, _ = a.srv.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
				Status: sessionlog.StatusIdle,
			})
		}
		return nil, status.Errorf(codes.FailedPrecondition, "the turn that asked for approval %q has ended: nothing was changed", approvalID)
	}

	logged := func(d string) (sessionlog.Event, error) {
		return a.srv.sessions.Append(sessionID, sessionlog.EventApprovalResolved, sessionlog.ApprovalResolvedPayload{
			ApprovalID: approvalID,
			Decision:   d,
		})
	}
	decision := req.GetDecision()
	untrust := func() {}
	if decision == scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT && snap.PendingApproval.CanTrust {
		// The agent trusts the clusters from here on. Those who ask the session
		// whether it still asks about changes must hear of it before it acts.
		var setter autoApprover
		if claim.ext == nil {
			setter, _ = a.srv.builtinRunner.(autoApprover)
		}
		untrust, err = a.srv.trust(sessionID, snap.PendingApproval.Clusters, setter)
		if err != nil {
			_, _ = logged(decisionDeny)
			claim.answer(scryv1.ApprovalDecision_APPROVAL_DECISION_DENY)
			return nil, status.Errorf(codes.FailedPrecondition, "%v: nothing was changed", err)
		}
		if setter != nil {
			// The trust is set, under the lock that revoking takes. Left to the
			// turn, it could come after a revocation and undo it.
			decision = scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE
		}
	}
	ev, err := logged(decStr)
	if err != nil {
		untrust()
		claim.answer(scryv1.ApprovalDecision_APPROVAL_DECISION_DENY)
		return nil, status.Errorf(codes.Internal, "append approval resolved: %v", err)
	}

	if !claim.answer(decision) {
		untrust()
		// The log goes on to say that the turn failed, once the lock is free.
		return nil, status.Error(codes.FailedPrecondition, "the runner left before it got the answer")
	}

	return &scryv1.ResolveApprovalResponse{Seq: ev.Seq}, nil
}

// trust stops the session from asking about changes to the clusters: all of them,
// or none if it fails. What was trusted before stays so when it is undone.
func (s *Server) trust(sessionID string, clusters []string, setter autoApprover) (undo func(), err error) {
	snap, _ := s.sessions.Snapshot(sessionID)
	var added []string
	undo = func() {
		for _, c := range added {
			if setter != nil {
				_ = setter.SetAutoApprove(sessionID, c, false)
			}
			_ = s.logTrust(sessionID, c, false)
		}
	}
	for _, c := range clusters {
		if !slices.Contains(snap.AutoApproved, c) {
			added = append(added, c)
			if err := s.logTrust(sessionID, c, true); err != nil {
				undo()
				return nil, fmt.Errorf("persist auto-approve: %w", err)
			}
		}
		if setter == nil {
			continue
		}
		// Even if the log has it: a daemon that restarted trusts nothing yet.
		if err := setter.SetAutoApprove(sessionID, c, true); err != nil {
			undo()
			return nil, fmt.Errorf("trust %s: %w", c, err)
		}
	}

	return undo, nil
}

func (s *Server) logTrust(sessionID, cluster string, trusted bool) error {
	_, err := s.sessions.Append(sessionID, sessionlog.EventAutoApproveChanged, sessionlog.AutoApprovePayload{
		Cluster:  cluster,
		Approved: trusted,
	})

	return err
}

func (a *agentService) SetMode(_ context.Context, req *scryv1.SetModeRequest) (*scryv1.SetModeResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	mode := AgentModeFromProto(req.GetMode())
	if mode == "" {
		return nil, status.Error(codes.InvalidArgument, "mode is required")
	}
	if _, ok := a.srv.sessions.Snapshot(sessionID); !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}

	defer a.srv.lockSession(sessionID)()
	if _, err := a.srv.sessions.Append(sessionID, sessionlog.EventModeChanged, sessionlog.ModeChangedPayload{
		Mode: mode,
	}); err != nil {
		return nil, status.Errorf(codes.Internal, "set mode: %v", err)
	}

	snap, _ := a.srv.sessions.Snapshot(sessionID)

	return &scryv1.SetModeResponse{Session: SessionSnapshotToProto(&snap)}, nil
}

func (a *agentService) SetModel(_ context.Context, req *scryv1.SetModelRequest) (*scryv1.SetModelResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	if req.GetModel() == "" {
		return nil, status.Error(codes.InvalidArgument, "model is required")
	}
	if _, ok := a.srv.sessions.Snapshot(sessionID); !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}

	if _, err := a.srv.sessions.Append(sessionID, sessionlog.EventModelChanged, sessionlog.ModelChangedPayload{
		Model: req.GetModel(),
	}); err != nil {
		return nil, status.Errorf(codes.Internal, "set model: %v", err)
	}

	snap, _ := a.srv.sessions.Snapshot(sessionID)

	return &scryv1.SetModelResponse{Session: SessionSnapshotToProto(&snap)}, nil
}

func (a *agentService) MarkRead(_ context.Context, req *scryv1.MarkReadRequest) (*scryv1.MarkReadResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	defer a.srv.lockSession(sessionID)()
	snap, ok := a.srv.sessions.Snapshot(sessionID)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}
	if snap.Unread {
		st := snap.Status
		if st == "" {
			st = sessionlog.StatusIdle
		}
		if _, err := a.srv.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: st,
			Unread: false,
		}); err != nil {
			return nil, status.Errorf(codes.Internal, "mark read: %v", err)
		}
		snap, _ = a.srv.sessions.Snapshot(sessionID)
	}

	return &scryv1.MarkReadResponse{Session: SessionSnapshotToProto(&snap)}, nil
}

func (a *agentService) SetAutoApprove(_ context.Context, req *scryv1.SetAutoApproveRequest) (*scryv1.SetAutoApproveResponse, error) {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Error(codes.InvalidArgument, "session_id is required")
	}
	cluster := req.GetCluster()
	if cluster == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster is required")
	}
	defer a.srv.lockSession(sessionID)()
	snap, ok := a.srv.sessions.Snapshot(sessionID)
	if !ok {
		return nil, status.Errorf(codes.NotFound, "session %q not found", sessionID)
	}
	if snap.Closed {
		return nil, status.Errorf(codes.FailedPrecondition, "session %q is closed", sessionID)
	}

	if !req.GetApproved() && slices.Contains(snap.AutoApproved, cluster) && a.srv.runsExternally(sessionID) {
		// Its runner keeps the trust, and the protocol has no way to take it back.
		return nil, status.Error(codes.FailedPrecondition, "this session's runner cannot take trust back: close the session instead")
	}

	aa, _ := a.srv.builtinRunner.(autoApprover)
	if req.GetApproved() {
		if _, err := a.srv.trust(sessionID, []string{cluster}, aa); err != nil {
			return nil, status.Errorf(codes.FailedPrecondition, "set auto-approve: %v", err)
		}
	} else {
		// The other way around than trusting: if this fails halfway, the log says
		// that changes go unasked, and not that they are asked about.
		if aa != nil {
			if err := aa.SetAutoApprove(sessionID, cluster, false); err != nil {
				return nil, status.Errorf(codes.FailedPrecondition, "set auto-approve: %v", err)
			}
		}
		if err := a.srv.logTrust(sessionID, cluster, false); err != nil {
			return nil, status.Errorf(codes.Internal, "persist auto-approve: %v", err)
		}
	}

	snap, _ = a.srv.sessions.Snapshot(sessionID)

	return &scryv1.SetAutoApproveResponse{Session: SessionSnapshotToProto(&snap)}, nil
}

func (a *agentService) ListWatches(_ context.Context, req *scryv1.ListWatchesRequest) (*scryv1.ListWatchesResponse, error) {
	mgr := a.srv.watchManager()
	if mgr == nil {
		return &scryv1.ListWatchesResponse{}, nil
	}

	filterSession := req.GetSessionId()
	infos := mgr.List()
	out := make([]*scryv1.WatchInfo, 0, len(infos))
	for i := range infos {
		if filterSession != "" && infos[i].SessionID != filterSession {
			continue
		}
		out = append(out, WatchInfoToProto(&infos[i]))
	}

	return &scryv1.ListWatchesResponse{Watches: out}, nil
}

func (a *agentService) CancelWatch(_ context.Context, req *scryv1.CancelWatchRequest) (*scryv1.CancelWatchResponse, error) {
	watchID := req.GetWatchId()
	if watchID == "" {
		return nil, status.Error(codes.InvalidArgument, "watch_id is required")
	}
	mgr := a.srv.watchManager()
	if mgr == nil {
		return &scryv1.CancelWatchResponse{Canceled: false}, nil
	}

	canceled := mgr.Cancel(watchID)
	if canceled {
		a.srv.rearmIdleTimer()
	}

	return &scryv1.CancelWatchResponse{Canceled: canceled}, nil
}

func (a *agentService) WatchSessions(req *scryv1.WatchSessionsRequest, stream scryv1.AgentService_WatchSessionsServer) error {
	ctx := stream.Context()
	includeClosed := req.GetIncludeClosed()

	ch := a.srv.sessions.SubscribeAll(ctx)
	initial := a.srv.sessions.ListSnapshots()

	byID := make(map[string]sessionlog.SessionSnapshot, len(initial))
	for i := range initial {
		byID[initial[i].ID] = initial[i]
	}

	if err := stream.Send(buildSessionsEvent(byID, includeClosed)); err != nil {
		return err
	}

	for snap := range ch {
		if prev, ok := byID[snap.ID]; ok && snap.LastSeq <= prev.LastSeq {
			continue
		}
		byID[snap.ID] = snap
		if err := stream.Send(buildSessionsEvent(byID, includeClosed)); err != nil {
			return err
		}
	}

	return nil
}

func buildSessionsEvent(byID map[string]sessionlog.SessionSnapshot, includeClosed bool) *scryv1.SessionsEvent {
	snaps := make([]sessionlog.SessionSnapshot, 0, len(byID))
	for _, snap := range byID { //nolint:gocritic // Values of a map cannot be pointed at.
		if snap.Closed && !includeClosed {
			continue
		}
		snaps = append(snaps, snap)
	}
	sort.Slice(snaps, func(i, j int) bool {
		if c := snaps[i].CreatedAt.Compare(snaps[j].CreatedAt); c != 0 {
			return c < 0
		}
		return snaps[i].ID < snaps[j].ID
	})

	out := make([]*scryv1.SessionSnapshot, 0, len(snaps))
	for i := range snaps {
		out = append(out, SessionSnapshotToProto(&snaps[i]))
	}

	return &scryv1.SessionsEvent{Sessions: out}
}

func (a *agentService) WatchTranscript(req *scryv1.WatchTranscriptRequest, stream scryv1.AgentService_WatchTranscriptServer) error {
	sessionID := req.GetSessionId()
	if sessionID == "" {
		return status.Error(codes.InvalidArgument, "session_id is required")
	}

	ch := a.srv.sessions.SubscribeSession(stream.Context(), sessionID, req.GetSinceSeq())
	for ev := range ch {
		if ev.Kind == sessionlog.EventAutoApproveChanged {
			continue
		}
		pb, err := TranscriptEventToProto(&ev)
		if err != nil {
			return status.Errorf(codes.Internal, "encode transcript event: %v", err)
		}
		if err := stream.Send(pb); err != nil {
			return err
		}
	}

	return nil
}

func (a *agentService) AttachRunner(stream scryv1.AgentService_AttachRunnerServer) error {
	ctx := stream.Context()

	scopedRunnerID, err := a.srv.authenticateRunner(ctx)
	if err != nil {
		return err
	}

	first, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return status.Error(codes.InvalidArgument, "missing initial runner hello")
		}
		return err
	}
	hello := first.GetHello()
	if hello == nil || hello.GetRunnerId() == "" {
		return status.Error(codes.InvalidArgument, "initial runner message must be hello with runner_id")
	}
	runnerID := hello.GetRunnerId()
	if scopedRunnerID != "" && scopedRunnerID != runnerID {
		return status.Errorf(codes.PermissionDenied, "token is not scoped for runner %q", runnerID)
	}

	runner := &attachedRunner{
		id:           runnerID,
		name:         hello.GetName(),
		models:       hello.GetModels(),
		capabilities: hello.GetCapabilities(),
		out:          make(chan *scryv1.DaemonMessage, 64),
		done:         make(chan struct{}),
	}

	a.srv.agentMu.Lock()
	prev := a.srv.extRunners[runnerID]
	if prev != nil {
		prev.detach()
	}
	a.srv.extRunners[runnerID] = runner
	a.srv.agentMu.Unlock()
	if prev != nil {
		a.srv.failTurnsOf(prev)
	}

	defer func() {
		a.srv.detachRunner(runner)
	}()

	errc := make(chan error, 2)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-runner.done:
				return
			case msg := <-runner.out:
				if sendErr := stream.Send(msg); sendErr != nil {
					errc <- sendErr
					return
				}
			}
		}
	}()
	// Apart from the wait below: handling an event takes the lock of its session,
	// and must not keep a runner that is gone from being detached.
	go func() { errc <- a.srv.receiveRunner(stream, runner) }()

	select {
	case err := <-errc:
		return err
	case <-runner.done:
		return status.Error(codes.Aborted, "the runner was replaced, or did not read its messages")
	}
}

func (s *Server) receiveRunner(stream grpc.BidiStreamingServer[scryv1.RunnerMessage, scryv1.DaemonMessage], runner *attachedRunner) error {
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return nil
		}
		if err != nil {
			return err
		}
		// A heartbeat only keeps the stream alive, and a second hello is ignored.
		if ev, ok := msg.Payload.(*scryv1.RunnerMessage_Event); ok {
			if err := s.handleRunnerEvent(runner, msg.GetTurnId(), ev.Event); err != nil {
				return err
			}
		}
	}
}

func (s *Server) authenticateRunner(ctx context.Context) (string, error) {
	token := extractRunnerToken(ctx)
	if token == "" {
		if s.opts.RequireRunnerToken {
			return "", status.Error(codes.Unauthenticated, "runner token is required")
		}
		return "", nil
	}

	s.agentMu.Lock()
	defer s.agentMu.Unlock()

	for stored, scopedID := range s.runnerTokens {
		if subtle.ConstantTimeCompare([]byte(stored), []byte(token)) == 1 {
			return scopedID, nil
		}
	}

	return "", status.Error(codes.Unauthenticated, "invalid runner token")
}

func extractRunnerToken(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if vals := md.Get(metaRunnerToken); len(vals) > 0 && vals[0] != "" {
		return vals[0]
	}
	if vals := md.Get(metaAuthorization); len(vals) > 0 {
		v := vals[0]
		if after, found := strings.CutPrefix(v, bearerPrefix); found {
			return strings.TrimSpace(after)
		}
	}

	return ""
}

func (s *Server) handleRunnerEvent(runner *attachedRunner, turnID string, pb *scryv1.TranscriptEvent) error {
	if pb == nil || pb.GetSessionId() == "" {
		return status.Error(codes.InvalidArgument, "runner transcript event requires session_id")
	}
	kind, payload, err := TranscriptEventFromProto(pb)
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "invalid runner event: %v", err)
	}
	ended := kind == sessionlog.EventAssistantDone || kind == sessionlog.EventError
	if p, ok := payload.(sessionlog.StatusChangedPayload); ok && p.Status == sessionlog.StatusIdle {
		ended = true
	}

	sid := pb.GetSessionId()
	ended, err = s.applyRunnerEvent(runner, turnID, sid, kind, payload, ended)
	if err != nil {
		return status.Errorf(codes.Internal, "append runner event: %v", err)
	}
	if ended {
		s.drainPendingTriage(sid)
	}

	return nil
}

// tellsWhatHappened is true for the events worth logging even after their turn
// was stopped or replaced: it may have changed a cluster by then. The others
// would end, or speak for, the turn that took its place.
func tellsWhatHappened(kind sessionlog.EventKind) bool {
	return kind == sessionlog.EventToolCall || kind == sessionlog.EventToolResult || kind == sessionlog.EventNotice
}

// applyRunnerEvent logs an event of the runner's current turn, and tells
// whether it ended that turn.
func (s *Server) applyRunnerEvent(
	runner *attachedRunner,
	turnID, sessionID string,
	kind sessionlog.EventKind,
	payload any,
	ends bool,
) (ended bool, err error) {
	defer s.lockSession(sessionID)()

	s.agentMu.Lock()
	turn := s.activeTurns[sessionID]
	s.agentMu.Unlock()
	stale := (turnID != "" && (turn == nil || turn.id != turnID)) || (turn != nil && turn.ext != runner)
	if stale && !tellsWhatHappened(kind) {
		slog.Debug("Dropped a runner event of another turn", slogs.ID, sessionID)
		return false, nil
	}
	if _, err := s.sessions.Append(sessionID, kind, payload); err != nil {
		return false, err
	}
	if stale {
		return false, nil
	}
	if !ends || turn == nil {
		return false, nil
	}
	if kind == sessionlog.EventAssistantDone {
		// As for the builtin runner. The turn is over, so a status the runner
		// sends after this is stale.
		if _, err := s.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: sessionlog.StatusIdle,
			Unread: true,
		}); err != nil {
			return false, err
		}
	}
	s.finishTurn(turn)

	return true, nil
}

func (s *Server) detachRunner(runner *attachedRunner) {
	s.agentMu.Lock()
	if cur, ok := s.extRunners[runner.id]; ok && cur == runner {
		delete(s.extRunners, runner.id)
	}
	s.agentMu.Unlock()

	runner.detach()
	s.failTurnsOf(runner)
}

func (s *Server) failTurnsOf(runner *attachedRunner) {
	var orphaned []*activeTurn
	s.agentMu.Lock()
	for _, turn := range s.activeTurns {
		if turn.ext == runner {
			orphaned = append(orphaned, turn)
		}
	}
	s.agentMu.Unlock()

	for _, turn := range orphaned {
		if s.failTurn(turn, "the runner disconnected before the turn ended") {
			s.drainPendingTriage(turn.sessionID)
		}
	}
}

// failTurn ends a turn whose runner is gone, unless another took its place. It
// waits for an answer being given to the turn, so the log shows the failure
// after it.
func (s *Server) failTurn(turn *activeTurn, reason string) bool {
	defer s.lockSession(turn.sessionID)()

	if !s.isCurrent(turn) {
		return false
	}
	_, _ = s.sessions.Append(turn.sessionID, sessionlog.EventError, sessionlog.ErrorPayload{Message: reason})
	s.finishTurn(turn)

	return true
}

func (s *Server) resolveSessionMeta(sessionID, overrideWS string) (wsID, runnerID string) {
	s.agentMu.Lock()
	meta := s.sessionMeta[sessionID]
	if meta != nil {
		wsID = meta.workspaceID
		runnerID = meta.runnerID
	}
	s.agentMu.Unlock()

	if overrideWS != "" {
		wsID = overrideWS
	}
	if wsID == "" {
		wsID = DefaultWorkspaceID
	}

	return wsID, runnerID
}

func (s *Server) selectRunner(runnerID string) (*attachedRunner, Runner, error) {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()

	if runnerID != "" {
		if ext, ok := s.extRunners[runnerID]; ok {
			return ext, nil, nil
		}
		if s.builtinRunner != nil && s.builtinRunner.ID() == runnerID {
			return nil, s.builtinRunner, nil
		}
		return nil, nil, status.Errorf(codes.Unavailable, "runner %q is not attached", runnerID)
	}

	if s.builtinRunner != nil {
		return nil, s.builtinRunner, nil
	}
	if len(s.extRunners) > 0 {
		ids := make([]string, 0, len(s.extRunners))
		for id := range s.extRunners {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return s.extRunners[ids[0]], nil, nil
	}

	return nil, nil, nil
}

// lockSession makes one step of checking a session and acting on what was
// found: starting or stopping a turn, answering an approval, changing who
// approves. Clients act on a session at the same time, and two turns started
// at once would leave one that nothing can stop.
func (s *Server) lockSession(id string) (unlock func()) {
	v, _ := s.sessionLocks.LoadOrStore(id, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()

	return mu.Unlock
}

// notAsking tells why a prompt could cut a turn short, or change a cluster
// without a question. It is blank for an idle session that asks every time.
func (s *Server) notAsking(snap *sessionlog.SessionSnapshot) string {
	switch {
	case s.hasActiveTurn(snap.ID):
		return "the agent is busy: stop it or wait for it first"
	case snap.Mode != "" && snap.Mode != modeSafety:
		return fmt.Sprintf("this session is in %s mode and can change clusters without asking", snap.Mode)
	case len(snap.AutoApproved) > 0:
		return fmt.Sprintf("this session changes %s without asking", strings.Join(snap.AutoApproved, ", "))
	default:
		return ""
	}
}

// dispatchTurn starts a turn in place of any running one. Callers hold the
// lock of the session.
func (s *Server) dispatchTurn(
	sessionID, wsID, prompt string,
	isEvent bool,
	snap *sessionlog.SessionSnapshot,
	ext *attachedRunner,
	builtin Runner,
) {
	s.stopSessionTurn(sessionID)
	if cur, ok := s.sessions.Snapshot(sessionID); ok && cur.PendingApproval != nil {
		// Idle withdraws the question of the turn just stopped.
		_, _ = s.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: sessionlog.StatusIdle,
		})
	}

	_, _ = s.sessions.Append(sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
		Status: sessionlog.StatusWorking,
	})

	wsEntry := s.getOrCreateWorkspace(wsID)
	wsState := wsEntry.store.Snapshot()
	wsCaps := wsEntry.store.Capabilities()

	if ext != nil {
		turn := &activeTurn{
			id:        newRandomID("turn"),
			sessionID: sessionID,
			ext:       ext,
		}
		s.agentMu.Lock()
		s.activeTurns[sessionID] = turn
		s.agentMu.Unlock()
		s.beginTurnActivity()

		ok := ext.send(&scryv1.DaemonMessage{
			Payload: &scryv1.DaemonMessage_AssignTurn{
				AssignTurn: &scryv1.RunnerAssignTurn{
					SessionId:      sessionID,
					Prompt:         prompt,
					WorkspaceState: WorkspaceStateToProto(&wsState, wsCaps),
					Mode:           AgentModeToProto(snap.Mode),
					Model:          snap.Model,
					TurnId:         turn.id,
				},
			},
		})
		if !ok {
			_, _ = s.sessions.Append(sessionID, sessionlog.EventError, sessionlog.ErrorPayload{
				Message: "the runner left before it got the prompt",
			})
			s.finishTurn(turn)
		}
		return
	}

	turnCtx, cancel := context.WithCancel(context.Background())
	turn := &activeTurn{
		sessionID: sessionID,
		cancel:    cancel,
	}
	s.agentMu.Lock()
	s.activeTurns[sessionID] = turn
	s.agentMu.Unlock()
	s.beginTurnActivity()

	sink := &inProcessTurnSink{
		srv:       s,
		sessionID: sessionID,
		wsID:      wsID,
		turn:      turn,
	}
	req := TurnRequest{
		SessionID:      sessionID,
		WorkspaceID:    wsID,
		Prompt:         prompt,
		WorkspaceState: wsState,
		Mode:           snap.Mode,
		Model:          snap.Model,
		IsEvent:        isEvent,
	}

	s.turnWG.Add(1)
	go func() {
		defer s.turnWG.Done()
		defer cancel()

		runErr := builtin.RunTurn(turnCtx, req, sink)
		s.settleTurn(turn, runErr)
		if !errors.Is(runErr, context.Canceled) {
			s.drainPendingTriage(sessionID)
		}
	}()
}

// settleTurn ends a turn of the builtin runner, and logs how it went unless it
// was stopped or replaced before.
func (s *Server) settleTurn(turn *activeTurn, runErr error) {
	defer s.lockSession(turn.sessionID)()
	defer s.finishTurn(turn)

	switch {
	case errors.Is(runErr, context.Canceled) || !s.isCurrent(turn):
	case runErr != nil:
		_, _ = s.sessions.Append(turn.sessionID, sessionlog.EventError, sessionlog.ErrorPayload{Message: runErr.Error()})
	default:
		_, _ = s.sessions.Append(turn.sessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: sessionlog.StatusIdle,
			Unread: true,
		})
	}
}

// isCurrent is false once the turn was stopped or replaced.
func (s *Server) isCurrent(turn *activeTurn) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()

	return s.activeTurns[turn.sessionID] == turn
}

func (s *Server) runsExternally(sessionID string) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	if turn := s.activeTurns[sessionID]; turn != nil {
		return turn.ext != nil
	}
	meta := s.sessionMeta[sessionID]
	if meta == nil || meta.runnerID == "" {
		return s.builtinRunner == nil
	}

	return s.builtinRunner == nil || meta.runnerID != s.builtinRunner.ID()
}

func (s *Server) hasActiveTurn(sessionID string) bool {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	_, ok := s.activeTurns[sessionID]

	return ok
}

func (s *Server) isClosed() bool {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()

	return s.closed
}

func (s *Server) drainPendingTriage(sessionID string) {
	if s.isClosed() {
		return
	}
	defer s.lockSession(sessionID)()
	s.agentMu.Lock()
	if _, busy := s.activeTurns[sessionID]; busy {
		s.agentMu.Unlock()
		return
	}
	queue := s.pendingTriage[sessionID]
	if len(queue) == 0 {
		s.agentMu.Unlock()
		return
	}
	next := queue[0]
	if len(queue) == 1 {
		delete(s.pendingTriage, sessionID)
	} else {
		s.pendingTriage[sessionID] = queue[1:]
	}
	s.agentMu.Unlock()

	snap, ok := s.sessions.Snapshot(sessionID)
	if !ok || snap.Closed {
		return
	}
	wsID, runnerID := s.resolveSessionMeta(sessionID, "")
	ext, builtin, err := s.selectRunner(runnerID)
	if err != nil || (ext == nil && builtin == nil) {
		return
	}
	if _, err := s.sessions.Append(sessionID, sessionlog.EventUserPrompt, sessionlog.UserPromptPayload{
		Text:      next.prompt,
		PromptGen: snap.PromptGen + 1,
		IsEvent:   next.isEvent,
	}); err != nil {
		return
	}
	s.dispatchTurn(sessionID, wsID, next.prompt, next.isEvent, &snap, ext, builtin)
}

func (s *Server) stopSessionTurn(sessionID string) bool {
	s.agentMu.Lock()
	turn, ok := s.activeTurns[sessionID]
	if !ok {
		s.agentMu.Unlock()
		return false
	}
	s.agentMu.Unlock()

	if turn.cancel != nil {
		turn.cancel()
	}
	if turn.ext != nil {
		turn.ext.send(&scryv1.DaemonMessage{
			Payload: &scryv1.DaemonMessage_CancelTurn{
				CancelTurn: &scryv1.RunnerCancelTurn{SessionId: sessionID, TurnId: turn.id},
			},
		})
	}
	s.finishTurn(turn)

	return true
}

func (s *Server) finishTurn(turn *activeTurn) {
	turn.mu.Lock()
	if turn.done {
		turn.mu.Unlock()
		return
	}
	turn.done = true
	turn.mu.Unlock()

	s.agentMu.Lock()
	if cur, ok := s.activeTurns[turn.sessionID]; ok && cur == turn {
		delete(s.activeTurns, turn.sessionID)
	}
	s.agentMu.Unlock()

	s.endTurnActivity()
}

func (s *Server) cancelAllTurns() {
	s.agentMu.Lock()
	clear(s.pendingTriage)
	turns := make([]*activeTurn, 0, len(s.activeTurns))
	for _, t := range s.activeTurns {
		turns = append(turns, t)
	}
	s.agentMu.Unlock()

	for _, t := range turns {
		if t.cancel != nil {
			t.cancel()
		}
		s.finishTurn(t)
	}
}

// approvalClaim is the right to answer an approval, held by one caller.
type approvalClaim struct {
	ext    *attachedRunner // Nil for the builtin runner.
	result func(scryv1.ApprovalDecision) *scryv1.DaemonMessage
	waiter *approvalWaiter
}

// answer lets the turn go on, and tells whether its runner was there to hear it.
// The turn acts at once, so what it may do is logged before.
func (c *approvalClaim) answer(d scryv1.ApprovalDecision) bool {
	if c.ext != nil {
		return c.ext.send(c.result(d))
	}
	c.waiter.ch <- d // Buffered, and claimed once. Later answers are not sent.

	return true
}

// claimApproval takes the right to answer an approval. It is nil when the turn
// that asked is no longer there to hear the answer.
func (s *Server) claimApproval(sessionID, approvalID string) *approvalClaim {
	s.agentMu.Lock()
	turn := s.activeTurns[sessionID]
	s.agentMu.Unlock()

	if turn == nil {
		return nil
	}
	if turn.ext != nil {
		if turn.ext.left() {
			return nil
		}
		return &approvalClaim{ext: turn.ext, result: func(d scryv1.ApprovalDecision) *scryv1.DaemonMessage {
			return &scryv1.DaemonMessage{
				Payload: &scryv1.DaemonMessage_ApprovalResult{
					ApprovalResult: &scryv1.RunnerApprovalResult{
						SessionId:  sessionID,
						ApprovalId: approvalID,
						Decision:   d,
					},
				},
			}
		}}
	}

	turn.mu.Lock()
	defer turn.mu.Unlock()
	w := turn.waiter
	if w == nil || (w.approvalID != "" && w.approvalID != approvalID) {
		return nil
	}
	turn.waiter = nil

	return &approvalClaim{waiter: w}
}

type inProcessTurnSink struct {
	srv       *Server
	sessionID string
	wsID      string
	turn      *activeTurn
}

func (k *inProcessTurnSink) Append(kind sessionlog.EventKind, payload any) (sessionlog.Event, error) {
	defer k.srv.lockSession(k.sessionID)()
	if !tellsWhatHappened(kind) && !k.srv.isCurrent(k.turn) {
		return sessionlog.Event{}, context.Canceled
	}

	return k.srv.sessions.Append(k.sessionID, kind, payload)
}

//nolint:gocritic // The signature is that of TurnSink.
func (k *inProcessTurnSink) RequestApproval(ctx context.Context, req sessionlog.ApprovalRequestedPayload) (scryv1.ApprovalDecision, error) {
	if req.ApprovalID == "" {
		req.ApprovalID = newRandomID("appr")
	}

	w := &approvalWaiter{
		approvalID: req.ApprovalID,
		ch:         make(chan scryv1.ApprovalDecision, 1),
	}

	k.turn.mu.Lock()
	k.turn.waiter = w
	k.turn.mu.Unlock()

	if _, err := k.Append(sessionlog.EventApprovalRequested, req); err != nil {
		k.turn.mu.Lock()
		if k.turn.waiter == w {
			k.turn.waiter = nil
		}
		k.turn.mu.Unlock()
		return scryv1.ApprovalDecision_APPROVAL_DECISION_UNSPECIFIED, err
	}

	select {
	case dec := <-w.ch:
		return dec, nil
	case <-ctx.Done():
		k.turn.mu.Lock()
		if k.turn.waiter == w {
			k.turn.waiter = nil
		}
		k.turn.mu.Unlock()
		return scryv1.ApprovalDecision_APPROVAL_DECISION_UNSPECIFIED, ctx.Err()
	}
}

func (k *inProcessTurnSink) DispatchWorkspace(cmd workspace.Command) (workspace.State, error) {
	st, _, err := k.srv.Workspace(k.wsID).Dispatch(cmd)
	return st, err
}

func (k *inProcessTurnSink) WorkspaceStore() *workspace.Store {
	return k.srv.Workspace(k.wsID)
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (s *Server) handleWatchFire(ev watch.FireEvent) {
	defer s.rearmIdleTimer()

	if ev.SessionID == "" {
		return
	}
	defer s.lockSession(ev.SessionID)()
	snap, ok := s.sessions.Snapshot(ev.SessionID)
	if !ok || snap.Closed {
		return
	}

	if ev.TimedOut || ev.Action == watch.ActionTriage {
		verb := "fired"
		if ev.TimedOut {
			verb = "timed out"
		}
		prompt := fmt.Sprintf("Watch %q %s (%s). Investigate what happened and explain concisely.", ev.Label, verb, ev.Reason)
		if ev.Cluster != "" {
			prompt = fmt.Sprintf("Watch %q on cluster %s %s (%s). Investigate what happened there and explain concisely.", ev.Label, ev.Cluster, verb, ev.Reason)
		}

		// Queue triage if a turn is already running on this session rather than
		// preempting an active user turn.
		s.agentMu.Lock()
		if _, busy := s.activeTurns[ev.SessionID]; busy {
			s.pendingTriage[ev.SessionID] = append(s.pendingTriage[ev.SessionID], queuedTurn{
				prompt:  prompt,
				isEvent: true,
			})
			s.agentMu.Unlock()
			return
		}
		s.agentMu.Unlock()

		wsID, runnerID := s.resolveSessionMeta(ev.SessionID, "")
		ext, builtin, err := s.selectRunner(runnerID)
		if err != nil || (ext == nil && builtin == nil) {
			return
		}
		if _, err := s.sessions.Append(ev.SessionID, sessionlog.EventUserPrompt, sessionlog.UserPromptPayload{
			Text:      prompt,
			PromptGen: snap.PromptGen + 1,
			IsEvent:   true,
		}); err != nil {
			return
		}
		s.dispatchTurn(ev.SessionID, wsID, prompt, true, &snap, ext, builtin)
		return
	}

	notice := fmt.Sprintf("Watch fired: %s (%s)", ev.Label, ev.Reason)
	_, _ = s.sessions.Append(ev.SessionID, sessionlog.EventNotice, sessionlog.NoticePayload{
		Level: "info",
		Text:  notice,
	})
	st := snap.Status
	if st == "" {
		st = sessionlog.StatusIdle
	}
	_, _ = s.sessions.Append(ev.SessionID, sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
		Status: st,
		Unread: true,
	})
}
