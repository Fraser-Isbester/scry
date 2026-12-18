// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/remote"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	remoteRPCTimeout = 10 * time.Second
	maxToolNoteLen   = 80
)

var _ agent.Conversation = (*remoteConversation)(nil)

// remoteConversation implements agent.Conversation backed by a daemon-hosted
// session on bosun serve's AgentService. Closing it only cancels the local
// transcript watch stream so quitting the TUI leaves the session alive on the
// daemon.
type remoteConversation struct {
	client      bosunv1.AgentServiceClient
	sessionID   string
	workspaceID string

	onSummary          func(summary string)
	onSummaryUpdate    func(summary string)
	onApproval         func(ap *bosunv1.PendingApproval)
	onApprovalResolved func(approvalID string)

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu             sync.Mutex
	closed         bool
	started        bool
	busy           bool
	info           agent.Info
	entries        []agent.Entry
	nextEntryID    int
	assistantEntry int
	toolEntries    map[string]int
	initialLastSeq uint64
	lastSeq        uint64
	subs           map[int]func(agent.Event)
	nextSubID      int
}

func newRemoteConversation(
	parent context.Context,
	client bosunv1.AgentServiceClient,
	workspaceID string,
	snap *bosunv1.SessionSnapshot,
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
		if m, ok := agentModeFromProto(snap.GetMode()); ok {
			info.Mode = m
		}
		st := snap.GetStatus()
		busy = st == bosunv1.SessionStatus_SESSION_STATUS_RUNNING ||
			st == bosunv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL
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
	stream, err := c.client.WatchTranscript(c.ctx, &bosunv1.WatchTranscriptRequest{
		SessionId: c.sessionID,
		SinceSeq:  0,
	})
	if err != nil {
		return
	}
	for {
		ev, err := stream.Recv()
		if err != nil {
			return
		}
		c.handleTranscriptEvent(ev)
	}
}

func (c *remoteConversation) isReplaying() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.initialLastSeq > 0 && c.lastSeq <= c.initialLastSeq
}

func (c *remoteConversation) Submit(text string) error {
	return c.sendPrompt(text)
}

func (c *remoteConversation) SubmitEvent(text string) error {
	return c.sendPrompt(text)
}

func (c *remoteConversation) sendPrompt(text string) error {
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

	_, err := c.client.SendPrompt(ctx, &bosunv1.SendPromptRequest{
		SessionId:   c.sessionID,
		WorkspaceId: c.workspaceID,
		Text:        text,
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
		_, _ = c.client.StopTurn(ctx, &bosunv1.StopTurnRequest{
			SessionId: c.sessionID,
		})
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

	if _, err := c.client.SetMode(ctx, &bosunv1.SetModeRequest{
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

	if _, err := c.client.SetModel(ctx, &bosunv1.SetModelRequest{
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
func (c *remoteConversation) Close() error {
	c.mu.Lock()
	alreadyClosed := c.closed
	started := c.started
	c.closed = true
	c.mu.Unlock()

	if !alreadyClosed {
		c.cancel()
	}
	if started {
		<-c.done
	}

	return nil
}

func (c *remoteConversation) resolveApproval(approvalID string, d agent.Decision) error {
	if c.client == nil {
		return agent.ErrClosed
	}
	ctx, cancel := context.WithTimeout(c.ctx, remoteRPCTimeout)
	defer cancel()

	_, err := c.client.ResolveApproval(ctx, &bosunv1.ResolveApprovalRequest{
		SessionId:  c.sessionID,
		ApprovalId: approvalID,
		Decision:   agentDecisionToProto(d),
	})

	return err
}

func (c *remoteConversation) updateFromSnapshot(snap *bosunv1.SessionSnapshot) {
	if snap == nil {
		return
	}
	changed := false
	c.mu.Lock()
	if m := snap.GetModel(); m != "" && m != c.info.Model {
		c.info.Model = m
		changed = true
	}
	if mode, ok := agentModeFromProto(snap.GetMode()); ok && mode != c.info.Mode {
		c.info.Mode = mode
		changed = true
	}
	c.mu.Unlock()
	if changed {
		c.emit(agent.Event{Kind: agent.EventInfoChanged})
	}
}

func (c *remoteConversation) emit(ev agent.Event) { //nolint:gocritic // matches agent.Event value semantics
	c.mu.Lock()
	subs := make([]func(agent.Event), 0, len(c.subs))
	for _, fn := range c.subs {
		subs = append(subs, fn)
	}
	c.mu.Unlock()

	for _, fn := range subs {
		fn(ev)
	}
}

func (c *remoteConversation) handleTranscriptEvent(pb *bosunv1.TranscriptEvent) {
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
		approvalReq        *bosunv1.PendingApproval
		approvalResolvedID string
		live               bool
	)

	c.mu.Lock()
	if pb.GetSeq() > c.lastSeq {
		c.lastSeq = pb.GetSeq()
	}
	live = pb.GetSeq() > c.initialLastSeq

	switch p := pb.Event.(type) {
	case *bosunv1.TranscriptEvent_SessionCreated:
		changed := false
		if m := p.SessionCreated.GetModel(); m != "" && m != c.info.Model {
			c.info.Model = m
			changed = true
		}
		if mode, ok := agentModeFromProto(p.SessionCreated.GetMode()); ok && mode != c.info.Mode {
			c.info.Mode = mode
			changed = true
		}
		if changed {
			events = append(events, agent.Event{Kind: agent.EventInfoChanged})
		}

	case *bosunv1.TranscriptEvent_UserPrompt:
		c.assistantEntry = 0
		c.nextEntryID++
		entry := agent.Entry{
			ID:   c.nextEntryID,
			Kind: agent.EntryUser,
			Text: p.UserPrompt.GetText(),
			At:   ts,
		}
		c.entries = append(c.entries, entry)
		events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)})
		summaryFallback = truncatePromptSummary(p.UserPrompt.GetText())

	case *bosunv1.TranscriptEvent_StatusChanged:
		switch p.StatusChanged.GetStatus() {
		case bosunv1.SessionStatus_SESSION_STATUS_RUNNING:
			if !c.busy {
				c.busy = true
				events = append(events, agent.Event{Kind: agent.EventTurnStarted})
			}
		case bosunv1.SessionStatus_SESSION_STATUS_IDLE:
			if c.busy {
				c.busy = false
				c.assistantEntry = 0
				events = append(events, agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopCanceled})
			}
		case bosunv1.SessionStatus_SESSION_STATUS_ERROR:
			if c.busy {
				c.busy = false
				c.assistantEntry = 0
				events = append(events, agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopError})
			}
		}

	case *bosunv1.TranscriptEvent_AssistantDelta:
		text := p.AssistantDelta.GetText()
		if text != "" {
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
				events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)})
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
				})
			}
		}

	case *bosunv1.TranscriptEvent_ToolCall:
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
		events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)})

	case *bosunv1.TranscriptEvent_ToolResult:
		st := agent.ToolDone
		if p.ToolResult.GetIsError() {
			st = agent.ToolFailed
		}
		output := p.ToolResult.GetOutput()
		note := firstLineNote(output)
		updated := false
		if eid, ok := c.toolEntries[p.ToolResult.GetCallId()]; ok {
			for i := len(c.entries) - 1; i >= 0; i-- {
				if c.entries[i].ID == eid && c.entries[i].Tool != nil {
					c.entries[i].Tool.Status = st
					c.entries[i].Tool.Note = note
					c.entries[i].Tool.Detail = output
					events = append(events, agent.Event{
						Kind:  agent.EventEntryUpdated,
						Entry: cloneAgentEntry(&c.entries[i]),
					})
					updated = true
					break
				}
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
			events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)})
		}

	case *bosunv1.TranscriptEvent_AssistantDone:
		if c.assistantEntry == 0 && p.AssistantDone.GetText() != "" {
			c.nextEntryID++
			entry := agent.Entry{
				ID:   c.nextEntryID,
				Kind: agent.EntryAssistant,
				Text: p.AssistantDone.GetText(),
				At:   ts,
			}
			c.entries = append(c.entries, entry)
			events = append(events, agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)})
		}
		c.assistantEntry = 0
		c.busy = false
		events = append(events, agent.Event{
			Kind: agent.EventTurnEnded,
			Stop: parseStopReason(p.AssistantDone.GetStopReason()),
		})

	case *bosunv1.TranscriptEvent_Error:
		c.assistantEntry = 0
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
			agent.Event{Kind: agent.EventEntryAdded, Entry: cloneAgentEntry(&entry)},
			agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopError, Err: errors.New(msg)},
		)

	case *bosunv1.TranscriptEvent_ModeChanged:
		if mode, ok := agentModeFromProto(p.ModeChanged.GetMode()); ok && mode != c.info.Mode {
			c.info.Mode = mode
			events = append(events, agent.Event{Kind: agent.EventInfoChanged})
		}

	case *bosunv1.TranscriptEvent_ModelChanged:
		if m := p.ModelChanged.GetModel(); m != "" && m != c.info.Model {
			c.info.Model = m
			events = append(events, agent.Event{Kind: agent.EventInfoChanged})
		}

	case *bosunv1.TranscriptEvent_SummaryUpdated:
		summaryExplicit = p.SummaryUpdated.GetSummary()

	case *bosunv1.TranscriptEvent_ApprovalRequested:
		if live {
			approvalReq = p.ApprovalRequested.GetApproval()
		}

	case *bosunv1.TranscriptEvent_ApprovalResolved:
		if live {
			approvalResolvedID = p.ApprovalResolved.GetApprovalId()
		}
	}
	c.mu.Unlock()

	for i := range events {
		c.emit(events[i])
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
}

// ------------------------------------------------------------------ App sync

// syncRemoteAgentSessions subscribes to AgentService.WatchSessions and hydrates
// daemon-hosted sessions into the TUI tab rail and panels.
func (a *App) syncRemoteAgentSessions(ctx context.Context, c *remote.Client, wsID string) {
	if c == nil || c.Agent() == nil {
		return
	}
	stream, err := c.Agent().WatchSessions(ctx, &bosunv1.WatchSessionsRequest{
		IncludeClosed: false,
	})
	if err != nil {
		return
	}
	for {
		ev, err := stream.Recv()
		if err != nil {
			return
		}
		snaps := ev.GetSessions()
		a.agentOnUI(func() {
			if ctx.Err() != nil {
				return
			}
			a.applyRemoteSessions(ctx, c, wsID, snaps)
		})
	}
}

// applyRemoteSessions reconciles a.agentSessions with the daemon's open session
// snapshots. Must run on the UI goroutine.
func (a *App) applyRemoteSessions(ctx context.Context, c *remote.Client, wsID string, snaps []*bosunv1.SessionSnapshot) {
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
			if snap.GetUnread() {
				drawerOpen := a.agentBody != nil && a.agentBody.shown
				isFocused := drawerOpen && a.activeSessionID == existing.ID && existing.Panel != nil && existing.Panel.HasFocus()
				if !isFocused {
					existing.Unread = true
				}
			}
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
	snap *bosunv1.SessionSnapshot,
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

	conv.onSummary = func(s string) {
		a.agentOnUI(func() {
			if sess.Summary == "" {
				sess.Summary = s
			}
		})
	}
	conv.onSummaryUpdate = func(s string) {
		a.agentOnUI(func() {
			if s != "" {
				sess.Summary = s
			}
		})
	}
	conv.onApproval = func(ap *bosunv1.PendingApproval) {
		a.agentOnUI(func() {
			a.handleRemoteApproval(sess, ap)
		})
	}
	conv.onApprovalResolved = func(approvalID string) {
		a.agentOnUI(func() {
			a.clearRemoteApproval(sess, approvalID)
		})
	}

	host.onPrompt = func(prompt string) { onAgentPrompt(sess, prompt) }
	host.onTurnEnd = func(stop agent.StopReason) {
		if conv.isReplaying() {
			return
		}
		a.onAgentTurnEnd(sess, stop)
	}
	host.onFocus = func() { sess.Unread = false }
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

// createRemoteAgentSession creates a new durable session on bosun serve and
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

	resp, err := c.Agent().CreateSession(callCtx, &bosunv1.CreateSessionRequest{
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

	_, err := rc.Agent().CloseSession(ctx, &bosunv1.CloseSessionRequest{
		SessionId: id,
	})
	if err != nil && status.Code(err) != codes.NotFound {
		return err
	}

	return nil
}

func (a *App) handleRemoteApproval(sess *agentSession, ap *bosunv1.PendingApproval) {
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

	agAp := &agent.Approval{
		Summary:  ap.GetSummary(),
		Detail:   ap.GetDiff(),
		CanTrust: ap.GetCanTrust(),
		Action: agent.Action{
			Verb:     "approve",
			Object:   ap.GetSummary(),
			Clusters: slices.Clone(ap.GetClusters()),
			Mutating: true,
		},
	}
	if len(agAp.Action.Clusters) == 1 {
		agAp.Action.Cluster = agAp.Action.Clusters[0]
	}

	answer := make(chan agent.Decision, 1)
	a.askApproval(rc.ctx, agAp, answer)

	go func() {
		select {
		case d := <-answer:
			_ = rc.resolveApproval(approvalID, d)
			a.agentOnUI(func() {
				if sess.pendingApprovalID == approvalID {
					sess.pendingApprovalID = ""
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
	a.dropApproval()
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

func agentModeToProto(m agent.Mode) bosunv1.AgentMode {
	switch m {
	case agent.ModeAuto:
		return bosunv1.AgentMode_AGENT_MODE_AUTO
	case agent.ModeDanger:
		return bosunv1.AgentMode_AGENT_MODE_DANGER
	default:
		return bosunv1.AgentMode_AGENT_MODE_SAFETY
	}
}

func agentModeFromProto(m bosunv1.AgentMode) (agent.Mode, bool) {
	switch m {
	case bosunv1.AgentMode_AGENT_MODE_SAFETY:
		return agent.ModeSafety, true
	case bosunv1.AgentMode_AGENT_MODE_AUTO:
		return agent.ModeAuto, true
	case bosunv1.AgentMode_AGENT_MODE_DANGER:
		return agent.ModeDanger, true
	default:
		return agent.ModeSafety, false
	}
}

func agentDecisionToProto(d agent.Decision) bosunv1.ApprovalDecision {
	switch d {
	case agent.ApproveOnce:
		return bosunv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE
	case agent.ApproveContext:
		return bosunv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT
	default:
		return bosunv1.ApprovalDecision_APPROVAL_DECISION_DENY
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
	case "error":
		return agent.StopError
	default:
		return agent.StopEnd
	}
}
