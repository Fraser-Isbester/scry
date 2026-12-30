// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/model"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/render"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	remoteRPCTimeout = 10 * time.Second
	maxToolNoteLen   = 80
)

var _ agent.Conversation = (*remoteConversation)(nil)

// remoteConversation implements agent.Conversation backed by a daemon-hosted
// session on scry serve's AgentService. Closing it only cancels the local
// transcript watch stream so quitting the TUI leaves the session alive on the
// daemon.
type remoteConversation struct {
	client      scryv1.AgentServiceClient
	sessionID   string
	workspaceID string

	onSummary          func(summary string)
	onSummaryUpdate    func(summary string)
	onApproval         func(ap *scryv1.PendingApproval)
	onApprovalResolved func(approvalID string)
	onModeChanged      func(mode agent.Mode)
	onSessionClosed    func()
	onError            func(msg string)

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu                sync.Mutex
	closed            bool
	started           bool
	busy              bool
	sawAssistantDelta bool
	info              agent.Info
	entries           []agent.Entry
	nextEntryID       int
	assistantEntry    int
	toolEntries       map[string]int
	initialLastSeq    uint64
	lastSeq           uint64
	subs              map[int]func(agent.Event)
	nextSubID         int
}

func newRemoteConversation(
	parent context.Context,
	client scryv1.AgentServiceClient,
	workspaceID string,
	snap *scryv1.SessionSnapshot,
) *remoteConversation {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)

	info := agent.Info{
		WritesEnabled: true,
		Mode:          agent.ModeSafety,
	}
	var (
		sid            string
		initialLastSeq uint64
		busy           bool
	)
	if snap != nil {
		sid = snap.GetSessionId()
		initialLastSeq = snap.GetLastSeq()
		info.Model = snap.GetModel()
		info.Provider = snap.GetProvider()
		info.WritesEnabled = snap.GetWritesEnabled()
		info.AutoApproved = slices.Clone(snap.GetAutoApproved())
		if m, ok := agentModeFromProto(snap.GetMode()); ok {
			info.Mode = m
		}
		st := snap.GetStatus()
		busy = st == scryv1.SessionStatus_SESSION_STATUS_RUNNING ||
			st == scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL
	}

	return &remoteConversation{
		client:         client,
		sessionID:      sid,
		workspaceID:    workspaceID,
		ctx:            ctx,
		cancel:         cancel,
		done:           make(chan struct{}),
		busy:           busy,
		info:           info,
		toolEntries:    make(map[string]int),
		initialLastSeq: initialLastSeq,
		subs:           make(map[int]func(agent.Event)),
	}
}

// start launches the WatchTranscript(since_seq=0) goroutine. Call this after
// agentPanel has subscribed so replayed and live events flow in order without
// any gap between Transcript() and Subscribe().
func (c *remoteConversation) start() {
	c.mu.Lock()
	if c.started || c.closed {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	go func() {
		defer close(c.done)
		c.watchLoop()
	}()
}

func (c *remoteConversation) watchLoop() {
	if c.client == nil || c.sessionID == "" {
		return
	}
	backoff := remoteStreamInitialBackoff
	for {
		if c.ctx.Err() != nil {
			return
		}
		c.mu.Lock()
		sinceSeq := c.lastSeq
		c.mu.Unlock()

		stream, err := c.client.WatchTranscript(c.ctx, &scryv1.WatchTranscriptRequest{
			SessionId: c.sessionID,
			SinceSeq:  sinceSeq,
		})
		if err != nil {
			if c.ctx.Err() != nil || status.Code(err) == codes.NotFound {
				return
			}
			if !sleepBackoff(c.ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}

		for {
			ev, err := stream.Recv()
			if err != nil {
				if c.ctx.Err() != nil || status.Code(err) == codes.NotFound {
					return
				}
				break
			}
			backoff = remoteStreamInitialBackoff
			c.handleTranscriptEvent(ev)
		}

		if !sleepBackoff(c.ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

func (c *remoteConversation) Submit(text string) error {
	return c.sendPrompt(text, false)
}

func (c *remoteConversation) SubmitEvent(text string) error {
	return c.sendPrompt(text, true)
}

func (c *remoteConversation) sendPrompt(text string, isEvent bool) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return agent.ErrClosed
	}
	if c.busy {
		c.mu.Unlock()
		return agent.ErrBusy
	}
	c.busy = true
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	_, err := c.client.SendPrompt(ctx, &scryv1.SendPromptRequest{
		SessionId:   c.sessionID,
		WorkspaceId: c.workspaceID,
		Text:        text,
		IsEvent:     isEvent,
	})
	if err != nil {
		c.mu.Lock()
		c.busy = false
		c.mu.Unlock()
		return err
	}

	return nil
}

func (c *remoteConversation) Cancel() {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed || c.client == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
		defer cancel()
		resp, err := c.client.StopTurn(ctx, &scryv1.StopTurnRequest{
			SessionId: c.sessionID,
		})
		if err != nil || (resp != nil && !resp.GetStopped()) {
			c.mu.Lock()
			wasBusy := c.busy
			c.busy = false
			c.assistantEntry = 0
			c.sawAssistantDelta = false
			c.mu.Unlock()
			if wasBusy {
				c.emit(agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopCanceled})
			}
			if err != nil && c.ctx.Err() == nil && c.onError != nil {
				c.onError("stop failed: " + err.Error())
			}
		}
	}()
}

func (c *remoteConversation) Reset() {
	c.Cancel()
}

func (c *remoteConversation) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.busy
}

func (c *remoteConversation) Transcript() []agent.Entry {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]agent.Entry, len(c.entries))
	for i := range c.entries {
		out[i] = cloneAgentEntry(&c.entries[i])
	}

	return out
}

func (c *remoteConversation) Subscribe(fn func(agent.Event)) func() {
	c.mu.Lock()
	c.nextSubID++
	id := c.nextSubID
	c.subs[id] = fn
	c.mu.Unlock()

	return func() {
		c.mu.Lock()
		delete(c.subs, id)
		c.mu.Unlock()
	}
}

func (c *remoteConversation) Info() agent.Info {
	c.mu.Lock()
	defer c.mu.Unlock()

	info := c.info
	info.AutoApproved = slices.Clone(c.info.AutoApproved)

	return info
}

func (c *remoteConversation) SetAutoApprove(contextName string, on bool) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return agent.ErrClosed
	}
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	resp, err := c.client.SetAutoApprove(ctx, &scryv1.SetAutoApproveRequest{
		SessionId: c.sessionID,
		Cluster:   contextName,
		Approved:  on,
	})
	if err != nil {
		return err
	}
	if resp != nil && resp.GetSession() != nil {
		c.updateFromSnapshot(resp.GetSession())
		return nil
	}

	c.mu.Lock()
	if on {
		if !slices.Contains(c.info.AutoApproved, contextName) {
			c.info.AutoApproved = append(c.info.AutoApproved, contextName)
		}
	} else {
		c.info.AutoApproved = slices.DeleteFunc(c.info.AutoApproved, func(s string) bool {
			return s == contextName
		})
	}
	c.mu.Unlock()
	c.emit(agent.Event{Kind: agent.EventInfoChanged})

	return nil
}

func (c *remoteConversation) SetMode(m agent.Mode) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return agent.ErrClosed
	}
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	if _, err := c.client.SetMode(ctx, &scryv1.SetModeRequest{
		SessionId: c.sessionID,
		Mode:      agentModeToProto(m),
	}); err != nil {
		return err
	}

	c.mu.Lock()
	c.info.Mode = m
	c.mu.Unlock()
	c.emit(agent.Event{Kind: agent.EventInfoChanged})

	return nil
}

func (c *remoteConversation) SetModel(opts agent.ModelOptions) error {
	if opts.Config == nil || opts.Config.Model == "" {
		return errors.New("model is required")
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return agent.ErrClosed
	}
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	if _, err := c.client.SetModel(ctx, &scryv1.SetModelRequest{
		SessionId: c.sessionID,
		Model:     opts.Config.Model,
	}); err != nil {
		return err
	}

	c.mu.Lock()
	c.info.Model = opts.Config.Model
	if opts.Config.Provider != "" {
		c.info.Provider = opts.Config.Provider
	}
	c.mu.Unlock()
	c.emit(agent.Event{Kind: agent.EventInfoChanged})

	return nil
}

// Close cancels only the local transcript watch stream. It never calls
// CloseSession on the daemon so quitting the TUI leaves the session alive.
// It does not block on watchLoop exiting because Close is called on the UI
// goroutine while watchLoop may be blocked waiting to dispatch a UI callback
// via QueueUpdateDraw.
func (c *remoteConversation) Close() error {
	c.mu.Lock()
	alreadyClosed := c.closed
	c.closed = true
	c.subs = make(map[int]func(agent.Event))
	c.mu.Unlock()

	if !alreadyClosed {
		c.cancel()
	}

	return nil
}

func (c *remoteConversation) resolveApproval(approvalID string, d agent.Decision) error {
	if c.client == nil {
		return agent.ErrClosed
	}
	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	_, err := c.client.ResolveApproval(ctx, &scryv1.ResolveApprovalRequest{
		SessionId:  c.sessionID,
		ApprovalId: approvalID,
		Decision:   agentDecisionToProto(d),
	})

	return err
}

func (c *remoteConversation) seenSeq() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.lastSeq
}

func (c *remoteConversation) updateFromSnapshot(snap *scryv1.SessionSnapshot) {
	if snap == nil {
		return
	}
	var (
		changed     bool
		modeChanged bool
		newMode     agent.Mode
	)
	c.mu.Lock()
	if m := snap.GetModel(); m != "" && m != c.info.Model {
		c.info.Model = m
		changed = true
	}
	if prov := snap.GetProvider(); prov != "" && prov != c.info.Provider {
		c.info.Provider = prov
		changed = true
	}
	if we := snap.GetWritesEnabled(); we != c.info.WritesEnabled {
		c.info.WritesEnabled = we
		changed = true
	}
	if auto := snap.GetAutoApproved(); !slices.Equal(c.info.AutoApproved, auto) {
		c.info.AutoApproved = slices.Clone(auto)
		changed = true
	}
	if mode, ok := agentModeFromProto(snap.GetMode()); ok && mode != c.info.Mode {
		c.info.Mode = mode
		newMode = mode
		modeChanged = true
		changed = true
	}
	c.mu.Unlock()
	if changed {
		c.emit(agent.Event{Kind: agent.EventInfoChanged})
	}
	if modeChanged && c.onModeChanged != nil {
		c.onModeChanged(newMode)
	}
}

func (c *remoteConversation) emit(ev agent.Event) { //nolint:gocritic // matches agent.Event value semantics
	c.mu.Lock()
	if c.closed || c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	subs := make([]func(agent.Event), 0, len(c.subs))
	for _, fn := range c.subs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()

	for _, fn := range subs {
		fn(ev)
	}
}

//nolint:gocyclo,funlen // One case per event, all under one lock.
func (c *remoteConversation) handleTranscriptEvent(pb *scryv1.TranscriptEvent) {
	if pb == nil || pb.Event == nil {
		return
	}
	ts := time.Now()
	if pb.GetTimestamp() != nil {
		ts = pb.GetTimestamp().AsTime()
	}

	var (
		events             []agent.Event
		summaryFallback    string
		summaryExplicit    string
		approvalReq        *scryv1.PendingApproval
		approvalResolvedID string
		modeChanged        bool
		newMode            agent.Mode
		sessionClosed      bool
		live               bool
	)

	c.mu.Lock()
	if c.closed || c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	if pb.GetSeq() > c.lastSeq {
		c.lastSeq = pb.GetSeq()
	}
	live = pb.GetSeq() > c.initialLastSeq
	replay := !live

	switch p := pb.Event.(type) {
	case *scryv1.TranscriptEvent_SessionCreated:
		changed := false
		if m := p.SessionCreated.GetModel(); m != "" && m != c.info.Model {
			c.info.Model = m
			changed = true
		}
		if mode, ok := agentModeFromProto(p.SessionCreated.GetMode()); ok && mode != c.info.Mode {
			c.info.Mode = mode
			newMode = mode
			modeChanged = true
			changed = true
		}
		if changed {
			events = append(events, agent.Event{Kind: agent.EventInfoChanged, Replay: replay})
		}

	case *scryv1.TranscriptEvent_SessionClosed:
		wasBusy := c.busy
		c.busy = false
		c.assistantEntry = 0
		c.sawAssistantDelta = false
		if wasBusy {
			events = append(events, agent.Event{
				Kind:   agent.EventTurnEnded,
				Stop:   agent.StopCanceled,
				Replay: replay,
			})
		}
		sessionClosed = true

	case *scryv1.TranscriptEvent_UserPrompt:
		c.assistantEntry = 0
		c.sawAssistantDelta = false
		c.nextEntryID++
		entry := agent.Entry{
			ID:   c.nextEntryID,
			Kind: agent.EntryUser,
			Text: p.UserPrompt.GetText(),
			At:   ts,
		}
		c.entries = append(c.entries, entry)
		events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})
		summaryFallback = truncatePromptSummary(compactUserPrompt(p.UserPrompt.GetText()))

	case *scryv1.TranscriptEvent_StatusChanged:
		switch p.StatusChanged.GetStatus() {
		case scryv1.SessionStatus_SESSION_STATUS_RUNNING:
			if !c.busy {
				c.busy = true
				events = append(events, agent.Event{Kind: agent.EventTurnStarted, Replay: replay})
			}
		case scryv1.SessionStatus_SESSION_STATUS_IDLE:
			if c.busy {
				c.busy = false
				c.assistantEntry = 0
				c.sawAssistantDelta = false
				events = append(events, agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopCanceled, Replay: replay})
			}
		case scryv1.SessionStatus_SESSION_STATUS_ERROR:
			if c.busy {
				c.busy = false
				c.assistantEntry = 0
				c.sawAssistantDelta = false
				events = append(events, agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopError, Replay: replay})
			}
		}

	case *scryv1.TranscriptEvent_AssistantDelta:
		text := p.AssistantDelta.GetText()
		if text != "" {
			c.sawAssistantDelta = true
			if c.assistantEntry == 0 {
				c.nextEntryID++
				entry := agent.Entry{
					ID:   c.nextEntryID,
					Kind: agent.EntryAssistant,
					Text: text,
					At:   ts,
				}
				c.assistantEntry = entry.ID
				c.entries = append(c.entries, entry)
				events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})
			} else {
				for i := len(c.entries) - 1; i >= 0; i-- {
					if c.entries[i].ID == c.assistantEntry {
						c.entries[i].Text += text
						break
					}
				}
				events = append(events, agent.Event{
					Kind:    agent.EventTextAppended,
					EntryID: c.assistantEntry,
					Text:    text,
					Replay:  replay,
				})
			}
		}

	case *scryv1.TranscriptEvent_ToolCall:
		c.assistantEntry = 0
		c.nextEntryID++
		entry := agent.Entry{
			ID:   c.nextEntryID,
			Kind: agent.EntryTool,
			Tool: &agent.ToolActivity{
				CallID: p.ToolCall.GetCallId(),
				Tool:   p.ToolCall.GetName(),
				Action: agent.Action{Verb: p.ToolCall.GetName()},
				Status: agent.ToolRunning,
			},
			At: ts,
		}
		if cid := p.ToolCall.GetCallId(); cid != "" {
			c.toolEntries[cid] = entry.ID
		}
		c.entries = append(c.entries, entry)
		events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})

	case *scryv1.TranscriptEvent_ToolResult:
		st := agent.ToolDone
		if p.ToolResult.GetIsError() {
			st = agent.ToolFailed
		}
		output := p.ToolResult.GetOutput()
		note := firstLineNote(output)
		updated := false
		if eid, ok := c.toolEntries[p.ToolResult.GetCallId()]; ok {
			for i := len(c.entries) - 1; i >= 0; i-- {
				if c.entries[i].ID != eid || c.entries[i].Tool == nil {
					continue
				}
				c.entries[i].Tool.Status = st
				c.entries[i].Tool.Note = note
				c.entries[i].Tool.Detail = output
				events = append(events, agent.Event{
					Kind:   agent.EventEntryUpdated,
					Entry:  cloneAgentEntry(&c.entries[i]),
					Replay: replay,
				})
				updated = true
				break
			}
		}
		if !updated {
			c.nextEntryID++
			entry := agent.Entry{
				ID:   c.nextEntryID,
				Kind: agent.EntryTool,
				Tool: &agent.ToolActivity{
					CallID: p.ToolResult.GetCallId(),
					Tool:   p.ToolResult.GetName(),
					Action: agent.Action{Verb: p.ToolResult.GetName()},
					Status: st,
					Note:   note,
					Detail: output,
				},
				At: ts,
			}
			c.entries = append(c.entries, entry)
			events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})
		}

	case *scryv1.TranscriptEvent_AssistantDone:
		if !c.sawAssistantDelta && p.AssistantDone.GetText() != "" {
			c.nextEntryID++
			entry := agent.Entry{
				ID:   c.nextEntryID,
				Kind: agent.EntryAssistant,
				Text: p.AssistantDone.GetText(),
				At:   ts,
			}
			c.entries = append(c.entries, entry)
			events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})
		}
		c.assistantEntry = 0
		c.sawAssistantDelta = false
		c.busy = false
		events = append(events, agent.Event{
			Kind:   agent.EventTurnEnded,
			Stop:   parseStopReason(p.AssistantDone.GetStopReason()),
			Replay: replay,
		})

	case *scryv1.TranscriptEvent_Error:
		c.assistantEntry = 0
		c.sawAssistantDelta = false
		c.busy = false
		msg := p.Error.GetMessage()
		c.nextEntryID++
		entry := agent.Entry{
			ID:    c.nextEntryID,
			Kind:  agent.EntryNotice,
			Level: agent.NoticeError,
			Text:  msg,
			At:    ts,
		}
		c.entries = append(c.entries, entry)
		events = append(events,
			agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay},
			agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopError, Err: errors.New(msg), Replay: replay},
		)

	case *scryv1.TranscriptEvent_Notice:
		c.nextEntryID++
		entry := agent.Entry{
			ID:    c.nextEntryID,
			Kind:  agent.EntryNotice,
			Level: parseNoticeLevel(p.Notice.GetLevel()),
			Text:  p.Notice.GetText(),
			At:    ts,
		}
		c.entries = append(c.entries, entry)
		events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry), Replay: replay})

	case *scryv1.TranscriptEvent_ModeChanged:
		if mode, ok := agentModeFromProto(p.ModeChanged.GetMode()); ok && mode != c.info.Mode {
			c.info.Mode = mode
			newMode = mode
			modeChanged = true
			events = append(events, agent.Event{Kind: agent.EventInfoChanged, Replay: replay})
		}

	case *scryv1.TranscriptEvent_ModelChanged:
		if m := p.ModelChanged.GetModel(); m != "" && m != c.info.Model {
			c.info.Model = m
			events = append(events, agent.Event{Kind: agent.EventInfoChanged, Replay: replay})
		}

	case *scryv1.TranscriptEvent_SummaryUpdated:
		summaryExplicit = p.SummaryUpdated.GetSummary()

	case *scryv1.TranscriptEvent_ApprovalRequested:
		if live {
			if ap := p.ApprovalRequested.GetApproval(); ap != nil {
				cp := &scryv1.PendingApproval{
					ApprovalId: ap.GetApprovalId(),
					Tool:       ap.GetTool(),
					Summary:    ap.GetSummary(),
					Diff:       ap.GetDiff(),
					Clusters:   slices.Clone(ap.GetClusters()),
					CanTrust:   ap.GetCanTrust(),
					Reason:     ap.GetReason(),
					Verb:       ap.GetVerb(),
					Object:     ap.GetObject(),
				}
				if cp.Verb == "" {
					cp.Verb = p.ApprovalRequested.GetVerb()
				}
				if cp.Object == "" {
					cp.Object = p.ApprovalRequested.GetObject()
				}
				if cp.Reason == "" {
					cp.Reason = p.ApprovalRequested.GetReason()
				}
				approvalReq = cp
			}
		}

	case *scryv1.TranscriptEvent_ApprovalResolved:
		if live {
			approvalResolvedID = p.ApprovalResolved.GetApprovalId()
		}
	}
	c.mu.Unlock()

	if c.ctx.Err() != nil {
		return
	}
	for i := range events {
		c.emit(events[i])
	}
	if c.ctx.Err() != nil {
		return
	}
	if modeChanged && c.onModeChanged != nil {
		c.onModeChanged(newMode)
	}
	if summaryFallback != "" && c.onSummary != nil {
		c.onSummary(summaryFallback)
	}
	if summaryExplicit != "" && c.onSummaryUpdate != nil {
		c.onSummaryUpdate(summaryExplicit)
	}
	if approvalReq != nil && c.onApproval != nil {
		c.onApproval(approvalReq)
	}
	if approvalResolvedID != "" && c.onApprovalResolved != nil {
		c.onApprovalResolved(approvalResolvedID)
	}
	if sessionClosed && c.onSessionClosed != nil {
		c.onSessionClosed()
	}
}

// ------------------------------------------------------------------ App sync

// syncRemoteAgentSessions subscribes to AgentService.WatchSessions and hydrates
// daemon-hosted sessions into the TUI tab rail and panels.
func (a *App) syncRemoteAgentSessions(ctx context.Context, c *remote.Client, wsID string) {
	if c == nil || c.Agent() == nil {
		return
	}
	backoff := remoteStreamInitialBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		stream, err := c.Agent().WatchSessions(ctx, &scryv1.WatchSessionsRequest{
			IncludeClosed: false,
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !sleepBackoff(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff)
			continue
		}
		for {
			ev, err := stream.Recv()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				break
			}
			backoff = remoteStreamInitialBackoff
			snaps := ev.GetSessions()
			a.refreshRemoteWatchCountAsync()
			a.agentOnUI(func() {
				if ctx.Err() != nil {
					return
				}
				a.applyRemoteSessions(ctx, c, wsID, snaps)
			})
		}

		if !sleepBackoff(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

// applyRemoteSessions reconciles a.agentSessions with the daemon's open session
// snapshots. Must run on the UI goroutine.
func (a *App) applyRemoteSessions(ctx context.Context, c *remote.Client, wsID string, snaps []*scryv1.SessionSnapshot) {
	seen := make(map[string]bool, len(snaps))
	for _, snap := range snaps {
		if snap == nil || snap.GetClosed() {
			continue
		}
		sid := snap.GetSessionId()
		if sid == "" {
			continue
		}
		seen[sid] = true

		if existing := a.findAgentSession(sid); existing != nil {
			existing.seenOnWatch = true
			if s := snap.GetSummary(); s != "" {
				existing.Summary = s
			} else if existing.Summary == "" && snap.GetTitle() != "" {
				existing.Summary = snap.GetTitle()
			}
			if pc := int(snap.GetPromptCount()); pc > existing.PromptCount {
				existing.PromptCount = pc
			}
			a.applyRemoteUnread(existing, snap)
			if rc, ok := existing.Conv.(*remoteConversation); ok {
				rc.updateFromSnapshot(snap)
			}
			if ap := snap.GetPendingApproval(); ap != nil {
				a.handleRemoteApproval(existing, ap)
			} else if existing.pendingApprovalID != "" {
				a.clearRemoteApproval(existing, existing.pendingApprovalID)
			}
			continue
		}

		sess := a.hydrateRemoteSession(ctx, c, wsID, snap)
		sess.seenOnWatch = true
		a.agentSessions = append(a.agentSessions, sess)
	}

	// Remove remote sessions that were previously observed on WatchSessions and
	// are no longer present (closed on the server). Sessions created locally and
	// not yet echoed by WatchSessions are preserved against stale frames.
	var toRemove []string
	for _, s := range a.agentSessions {
		if s.remote && s.seenOnWatch && !seen[s.ID] {
			toRemove = append(toRemove, s.ID)
		}
	}
	for _, id := range toRemove {
		_ = a.removeLocalAgentSession(id)
	}

	// If no session is active yet and we hydrated at least one, select the first
	// so Ctrl-X immediately opens it instead of creating a new tab.
	if a.activeSessionID == "" && len(a.agentSessions) > 0 {
		first := a.agentSessions[0]
		a.activeSessionID = first.ID
		a.agentPanel = first.Panel
		if first.Conv != nil {
			a.agentMode = first.Conv.Info().Mode
		}
		if a.agentBody != nil {
			a.agentBody.panel = first.Panel
		}
	}
}

// hydrateRemoteSession builds a local agentSession + remoteConversation +
// agentPanel for an open daemon session and starts its transcript watch stream.
func (a *App) hydrateRemoteSession(
	ctx context.Context,
	c *remote.Client,
	wsID string,
	snap *scryv1.SessionSnapshot,
) *agentSession {
	sid := snap.GetSessionId()
	host := a.newAgentHost()
	conv := newRemoteConversation(ctx, c.Agent(), wsID, snap)
	p := newAgentPanel(host, conv)
	a.Styles.AddListener(p)

	summary := snap.GetSummary()
	if summary == "" {
		summary = snap.GetTitle()
	}
	sess := &agentSession{
		ID:          sid,
		Conv:        conv,
		Panel:       p,
		Summary:     summary,
		Unread:      snap.GetUnread(),
		PromptCount: int(snap.GetPromptCount()),
		remote:      true,
	}
	if cfg, _ := a.agentConfig(); cfg != nil {
		cp := *cfg
		if m := snap.GetModel(); m != "" {
			cp.Model = m
		}
		sess.Config = &cp
	}

	if a.activeSessionID == "" || a.activeSessionID == sid {
		a.agentMode = conv.Info().Mode
	}

	conv.onSummary = func(s string) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			if sess.Summary == "" {
				sess.Summary = s
			}
		})
	}
	conv.onSummaryUpdate = func(s string) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			if s != "" {
				sess.Summary = s
			}
		})
	}
	conv.onApproval = func(ap *scryv1.PendingApproval) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			a.handleRemoteApproval(sess, ap)
		})
	}
	conv.onApprovalResolved = func(approvalID string) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			a.clearRemoteApproval(sess, approvalID)
		})
	}
	conv.onModeChanged = func(mode agent.Mode) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			if a.activeSessionID == sess.ID {
				a.agentMode = mode
			}
		})
	}
	conv.onSessionClosed = func() {
		a.agentOnUI(func() {
			_ = a.removeLocalAgentSession(sess.ID)
		})
	}
	conv.onError = func(msg string) {
		a.agentOnUI(func() {
			if conv.ctx.Err() != nil {
				return
			}
			a.agentFlash(model.FlashErr, "agent: "+msg)
		})
	}

	host.onPrompt = func(prompt string) { onAgentPrompt(sess, prompt) }
	host.onTurnEnd = func(stop agent.StopReason) {
		a.onAgentTurnEnd(sess, stop)
	}
	host.onFocus = func() { a.markSessionRead(sess) }
	host.tabInfo = func() (int, string) { return a.agentSessionTabInfo(sess) }
	host.tabs = a.agentTabs
	host.selectTab = a.jumpAgentTab
	host.nextTab = func() { a.cycleAgentTab(1) }
	host.prevTab = func() { a.cycleAgentTab(-1) }
	host.closeSession = a.closeActiveAgentTab

	conv.start()

	if ap := snap.GetPendingApproval(); ap != nil {
		a.handleRemoteApproval(sess, ap)
	}

	return sess
}

// createRemoteAgentSession creates a new durable session on scry serve and
// hydrates it into a.agentSessions as the active tab.
func (a *App) createRemoteAgentSession(ctx context.Context, c *remote.Client, wsID string) bool {
	if c == nil || c.Agent() == nil {
		a.agentFlash(model.FlashErr, errAgentMissing)
		return false
	}

	var modelName string
	if cfg, err := a.agentConfig(); err == nil && cfg != nil {
		modelName = cfg.Model
	}

	callCtx, cancel := context.WithTimeout(ctx, remoteRPCTimeout)
	defer cancel()

	resp, err := c.Agent().CreateSession(callCtx, &scryv1.CreateSessionRequest{
		WorkspaceId: wsID,
		Mode:        agentModeToProto(a.agentMode),
		Model:       modelName,
	})
	if err != nil {
		a.agentFlash(model.FlashErr, "agent: "+err.Error())
		return false
	}
	snap := resp.GetSession()
	if snap == nil || snap.GetSessionId() == "" {
		a.agentFlash(model.FlashErr, "agent: server returned empty session")
		return false
	}

	sess := a.findAgentSession(snap.GetSessionId())
	if sess == nil {
		sess = a.hydrateRemoteSession(ctx, c, wsID, snap)
		a.agentSessions = append(a.agentSessions, sess)
	}
	a.activeSessionID = sess.ID
	a.agentPanel = sess.Panel
	if sess.Conv != nil {
		a.agentMode = sess.Conv.Info().Mode
	}
	if a.agentBody != nil {
		a.agentBody.panel = sess.Panel
	}

	return true
}

func (a *App) closeRemoteSessionOnDaemon(id string) error {
	rc, _, _ := a.remoteAttachment()
	if rc == nil || rc.Agent() == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteRPCTimeout)
	defer cancel()

	_, err := rc.Agent().CloseSession(ctx, &scryv1.CloseSessionRequest{
		SessionId: id,
	})
	if err != nil && status.Code(err) != codes.NotFound {
		return err
	}

	return nil
}

// applyRemoteUnread folds the daemon's unread mark into the tab.
func (a *App) applyRemoteUnread(sess *agentSession, snap *scryv1.SessionSnapshot) {
	if !snap.GetUnread() {
		// A snapshot from before the turn's end says nothing about its mark.
		if snap.GetStatus() == scryv1.SessionStatus_SESSION_STATUS_IDLE && snap.GetLastSeq() >= sess.viewedTurnSeq {
			sess.viewedTurnSeq = 0
		}
		return
	}
	drawerOpen := a.agentBody != nil && a.agentBody.shown
	if (drawerOpen && a.activeSessionID == sess.ID) || sess.viewedTurnSeq > 0 {
		sess.Unread = false
		a.markRemoteSessionRead(sess)
		return
	}
	sess.Unread = true
}

func (a *App) markSessionRead(sess *agentSession) {
	if sess == nil {
		return
	}
	wasUnread := sess.Unread
	sess.Unread = false
	if !wasUnread {
		return
	}
	a.markRemoteSessionRead(sess)
}

func (a *App) markRemoteSessionRead(sess *agentSession) {
	if sess == nil || !sess.remote {
		return
	}
	rc, _, rctx := a.remoteAttachment()
	if rc == nil || rc.Agent() == nil {
		return
	}
	parent := rctx
	if parent == nil {
		parent = context.Background()
	}
	sid := sess.ID
	go func() {
		callCtx, cancel := context.WithTimeout(parent, remoteFleetSyncTimeout)
		defer cancel()
		_, _ = rc.Agent().MarkRead(callCtx, &scryv1.MarkReadRequest{
			SessionId: sid,
		})
	}()
}

func (a *App) listRemoteWatches(rc *remote.Client) []*render.WatchEntry {
	if rc == nil || rc.Agent() == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteFleetSyncTimeout)
	defer cancel()

	resp, err := rc.Agent().ListWatches(ctx, &scryv1.ListWatchesRequest{})
	if err != nil {
		return nil
	}
	raw := resp.GetWatches()
	a.remoteWatchCnt.Store(int32(len(raw)))

	out := make([]*render.WatchEntry, 0, len(raw))
	for _, w := range raw {
		if w == nil {
			continue
		}
		target := w.GetResource()
		if ns := w.GetNamespace(); ns != "" && target != "" {
			target = ns + "/" + target
		} else if ns != "" {
			target = ns
		}
		if target == "" {
			target = "-"
		}
		cluster := w.GetCluster()
		if cluster == "" {
			cluster = "default"
		}
		exp := noneLabel
		if ts := w.GetExpiresAt(); ts != nil && !ts.AsTime().IsZero() {
			exp = time.Until(ts.AsTime()).Truncate(time.Second).String()
		}
		out = append(out, &render.WatchEntry{
			ID:      w.GetId(),
			Label:   w.GetLabel(),
			Kind:    w.GetKind(),
			Cluster: cluster,
			Target:  target,
			Action:  w.GetAction(),
			Expires: exp,
		})
	}

	return out
}

func (a *App) cancelRemoteWatch(rc *remote.Client, id string) error {
	if rc == nil || rc.Agent() == nil {
		return fmt.Errorf("watch %q not found", id)
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteFleetSyncTimeout)
	defer cancel()

	resp, err := rc.Agent().CancelWatch(ctx, &scryv1.CancelWatchRequest{
		WatchId: id,
	})
	if err != nil {
		return err
	}
	if !resp.GetCanceled() {
		return fmt.Errorf("watch %q not found", id)
	}
	a.refreshRemoteWatchCountAsync()

	return nil
}

func (a *App) refreshRemoteWatchCountAsync() {
	rc, _, rctx := a.remoteAttachment()
	if rc == nil || rc.Agent() == nil {
		return
	}
	parent := rctx
	if parent == nil {
		parent = context.Background()
	}
	go func() {
		callCtx, cancel := context.WithTimeout(parent, remoteFleetSyncTimeout)
		defer cancel()
		resp, err := rc.Agent().ListWatches(callCtx, &scryv1.ListWatchesRequest{})
		if err != nil {
			return
		}
		a.remoteWatchCnt.Store(int32(len(resp.GetWatches())))
	}()
}

func (a *App) handleRemoteApproval(sess *agentSession, ap *scryv1.PendingApproval) {
	if sess == nil || ap == nil || ap.GetApprovalId() == "" {
		return
	}
	if sess.pendingApprovalID == ap.GetApprovalId() {
		return
	}
	rc, ok := sess.Conv.(*remoteConversation)
	if !ok {
		return
	}

	approvalID := ap.GetApprovalId()
	sess.pendingApprovalID = approvalID

	verb := strings.TrimSpace(ap.GetVerb())
	if verb == "" {
		verb = strings.TrimSpace(ap.GetTool())
	}
	if verb == "" {
		verb = "action"
	}
	obj := strings.TrimSpace(ap.GetObject())
	reason := strings.TrimSpace(ap.GetReason())

	agAp := &agent.Approval{
		Summary:  ap.GetSummary(),
		Reason:   reason,
		Detail:   ap.GetDiff(),
		CanTrust: ap.GetCanTrust(),
		Action: agent.Action{
			Verb:     verb,
			Object:   obj,
			Clusters: slices.Clone(ap.GetClusters()),
			Mutating: true,
		},
	}
	if len(agAp.Action.Clusters) == 1 {
		agAp.Action.Cluster = agAp.Action.Clusters[0]
	}

	answer := make(chan agent.Decision, 1)
	a.askApprovalForSession(rc.ctx, sess, agAp, answer)

	go func() {
		select {
		case d := <-answer:
			err := rc.resolveApproval(approvalID, d)
			a.agentOnUI(func() {
				if err != nil {
					a.agentFlash(model.FlashErr, "agent: approval failed: "+err.Error())
				}
				if sess.pendingApprovalID == approvalID {
					sess.pendingApprovalID = ""
					a.dropApprovalForSession(sess)
				}
			})
		case <-rc.ctx.Done():
		}
	}()
}

func (a *App) clearRemoteApproval(sess *agentSession, approvalID string) {
	if sess == nil || sess.pendingApprovalID == "" {
		return
	}
	if approvalID != "" && sess.pendingApprovalID != approvalID {
		return
	}
	sess.pendingApprovalID = ""
	a.dropApprovalForSession(sess)
}

// levelError is how the server names an error.
const levelError = "error"

func parseNoticeLevel(level string) agent.NoticeLevel {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case levelError, "err":
		return agent.NoticeError
	case "warn", "warning":
		return agent.NoticeWarn
	default:
		return agent.NoticeInfo
	}
}

// ------------------------------------------------------------------ helpers

func cloneAgentEntry(e *agent.Entry) agent.Entry {
	cp := *e
	if e.Tool != nil {
		t := *e.Tool
		t.Action.Clusters = slices.Clone(e.Tool.Action.Clusters)
		cp.Tool = &t
	}

	return cp
}

func firstLineNote(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > maxToolNoteLen {
		return s[:maxToolNoteLen] + "…"
	}

	return s
}

func agentModeToProto(m agent.Mode) scryv1.AgentMode {
	switch m {
	case agent.ModeAuto:
		return scryv1.AgentMode_AGENT_MODE_AUTO
	case agent.ModeDanger:
		return scryv1.AgentMode_AGENT_MODE_DANGER
	default:
		return scryv1.AgentMode_AGENT_MODE_SAFETY
	}
}

func agentModeFromProto(m scryv1.AgentMode) (agent.Mode, bool) {
	switch m {
	case scryv1.AgentMode_AGENT_MODE_SAFETY:
		return agent.ModeSafety, true
	case scryv1.AgentMode_AGENT_MODE_AUTO:
		return agent.ModeAuto, true
	case scryv1.AgentMode_AGENT_MODE_DANGER:
		return agent.ModeDanger, true
	default:
		return agent.ModeSafety, false
	}
}

func agentDecisionToProto(d agent.Decision) scryv1.ApprovalDecision {
	switch d {
	case agent.ApproveOnce:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE
	case agent.ApproveContext:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT
	default:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_DENY
	}
}

func parseStopReason(s string) agent.StopReason {
	switch s {
	case "tool_use":
		return agent.StopToolUse
	case "max_tokens":
		return agent.StopMaxTokens
	case "max_steps":
		return agent.StopMaxSteps
	case "canceled":
		return agent.StopCanceled
	case "refusal":
		return agent.StopRefusal
	case levelError:
		return agent.StopError
	default:
		return agent.StopEnd
	}
}
