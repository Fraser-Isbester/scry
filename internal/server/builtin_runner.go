// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/discover"
	"github.com/fraser-isbester/scry/internal/agent/loop"
	"github.com/fraser-isbester/scry/internal/agent/provider"
	"github.com/fraser-isbester/scry/internal/agent/tools"
	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/fraser-isbester/scry/internal/workspace"
)

// DefaultBuiltinRunnerID is the default runner ID reported by BuiltinRunner.
const DefaultBuiltinRunnerID = "builtin"

var (
	_ Runner          = (*BuiltinRunner)(nil)
	_ sessionCloser   = (*BuiltinRunner)(nil)
	_ watchFireBinder = (*BuiltinRunner)(nil)
	_ watchProvider   = (*BuiltinRunner)(nil)
	_ autoApprover    = (*BuiltinRunner)(nil)
	_ io.Closer       = (*BuiltinRunner)(nil)
)

// BuiltinRunnerOptions configures an in-process agent.Conversation runner
// hosted inside the scry core Server.
type BuiltinRunnerOptions struct {
	// ID is the runner identifier reported to Server. Defaults to "builtin".
	ID string

	// Opener builds a new agent.Conversation for a session. Defaults to
	// loop.Open when nil.
	Opener agent.Opener

	// Config supplies the agent configuration passed in agent.Deps.Config.
	Config *config.Agent

	// ConfigErr carries any configuration error (e.g. from config.yaml) so it
	// is surfaced explicitly on turn start instead of being swallowed.
	ConfigErr error

	// DiscoverFind optionally overrides zero-config credential discovery.
	// When Config is nil and Opener is nil (default loop.Open), BuiltinRunner
	// discovers credentials from the environment via discover.Find.
	DiscoverFind func(ctx context.Context) []discover.Candidate

	// DiscoverResolve optionally overrides model resolution for a discovered
	// candidate. Defaults to DiscoverCatalog.Pick.
	DiscoverResolve func(ctx context.Context, c *discover.Candidate, retry bool) (discover.Choice, error)

	// DiscoverCatalog optionally supplies a shared discover.Catalog for model
	// resolution and LightModel lookup.
	DiscoverCatalog *discover.Catalog

	// Fleet supplies the multi-cluster fleet passed in agent.Deps.Fleet.
	Fleet agent.Fleet

	// FleetManager optionally supplies the concrete *fleet.Fleet used to wire
	// K8s event/condition and PromQL sources into the runner's watch.Manager.
	FleetManager *fleet.Fleet

	// Watches optionally supplies a shared watch.Manager. When nil,
	// BuiltinRunner creates and owns its own watch.Manager.
	Watches *watch.Manager

	// OnWatchFire optionally handles fired watch events. Server.New also
	// binds its session-routing handler via SetWatchFireHandler.
	OnWatchFire func(watch.FireEvent)

	// ReadOnly reports whether a cluster context is read-only.
	ReadOnly func(contextName string) bool

	// Aliases returns the context -> alias map for prompt context.
	Aliases func() map[string]string

	// RootNS is the Istio root namespace, if configured.
	RootNS string

	// Source labels the origin of tool calls in audit logs. Defaults to "daemon".
	Source string

	// ExtraTools are appended to agent.Deps.ExtraTools for every conversation.
	ExtraTools []agent.Named

	// LightModel optionally resolves a lightweight model for auto-mode gatekeeping.
	LightModel func(ctx context.Context) (string, error)
}

// BuiltinRunner implements server.Runner backed by internal/agent/loop
// conversations so server-hosted agent sessions persist across TUI disconnects.
type BuiltinRunner struct {
	opts            BuiltinRunnerOptions
	opener          agent.Opener
	discoverEnabled bool
	watchMgr        *watch.Manager
	ownsWatchMgr    bool

	mu            sync.Mutex
	closed        bool
	sessions      map[string]*builtinSession
	onWatchFire   func(watch.FireEvent)
	catalog       *discover.Catalog
	discoveredCfg *config.Agent
}

type builtinSession struct {
	turnMu sync.Mutex
	// trustMu keeps a conversation that is opening from bringing back trust that
	// was revoked meanwhile. It is taken before mu.
	trustMu sync.Mutex

	mu           sync.Mutex
	conv         agent.Conversation
	sink         TurnSink
	wsStore      *workspace.Store
	mode         string
	model        string
	autoApproved map[string]bool
}

// NewBuiltinRunner constructs an in-process Runner backed by opts.Opener
// (defaulting to loop.Open).
//
//nolint:gocritic // BuiltinRunnerOptions is a configuration value passed once at startup.
func NewBuiltinRunner(opts BuiltinRunnerOptions) *BuiltinRunner {
	if opts.ID == "" {
		opts.ID = DefaultBuiltinRunnerID
	}
	if opts.Source == "" {
		opts.Source = "daemon"
	}
	discoverEnabled := opts.Opener == nil || opts.DiscoverFind != nil || opts.DiscoverResolve != nil
	opener := opts.Opener
	if opener == nil {
		opener = loop.Open
	}

	r := &BuiltinRunner{
		opts:            opts,
		opener:          opener,
		discoverEnabled: discoverEnabled,
		sessions:        make(map[string]*builtinSession),
		onWatchFire:     opts.OnWatchFire,
		catalog:         opts.DiscoverCatalog,
	}
	if opts.Watches != nil {
		r.watchMgr = opts.Watches
	} else {
		wopts := &watch.Options{
			OnFire: r.handleWatchFire,
		}
		if opts.FleetManager != nil {
			wopts.K8sEvents = watch.NewFleetK8sEventSource(opts.FleetManager)
			wopts.K8sConditions = watch.NewFleetK8sConditionChecker(opts.FleetManager)
			wopts.Prom = watch.NewFleetPromEvaluator(opts.FleetManager)
		}
		r.watchMgr = watch.NewManager(wopts)
		r.ownsWatchMgr = true
	}

	return r
}

// Watches returns the watch.Manager used by sessions hosted in this runner.
func (r *BuiltinRunner) Watches() *watch.Manager {
	return r.watchMgr
}

// SetWatchFireHandler registers the callback invoked when a daemon-hosted watch
// fires.
func (r *BuiltinRunner) SetWatchFireHandler(fn func(watch.FireEvent)) {
	r.mu.Lock()
	r.onWatchFire = fn
	r.mu.Unlock()
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (r *BuiltinRunner) handleWatchFire(ev watch.FireEvent) {
	r.mu.Lock()
	fn := r.onWatchFire
	closed := r.closed
	r.mu.Unlock()
	if closed || fn == nil {
		return
	}
	fn(ev)
}

// ID implements Runner.
func (r *BuiltinRunner) ID() string {
	return r.opts.ID
}

// RunTurn implements Runner by executing req.Prompt on the session's
// persistent agent.Conversation and streaming all events into sink.
//
//nolint:gocritic // TurnRequest matches the Runner interface signature.
func (r *BuiltinRunner) RunTurn(ctx context.Context, req TurnRequest, sink TurnSink) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	sess, err := r.getOrCreateSession(req.SessionID)
	if err != nil {
		return err
	}

	sess.turnMu.Lock()
	defer sess.turnMu.Unlock()

	if err = ctx.Err(); err != nil {
		return err
	}

	var wsStore *workspace.Store
	if sink != nil {
		wsStore = sink.WorkspaceStore()
	}
	sess.setActive(sink, wsStore)
	defer sess.clearActive()

	conv, err := r.ensureConversation(ctx, sess, &req)
	if err != nil {
		return err
	}
	r.syncSessionSettings(ctx, sess, conv, &req)

	queue := newEventQueue()
	unsub := conv.Subscribe(queue.push)
	defer unsub()

	if req.IsEvent {
		if err := conv.SubmitEvent(req.Prompt); err != nil {
			return err
		}
	} else {
		if err := conv.Submit(req.Prompt); err != nil {
			return err
		}
	}

	turnDone := make(chan struct{})
	defer close(turnDone)
	go func() {
		select {
		case <-ctx.Done():
			conv.Cancel()
		case <-turnDone:
		}
	}()

	return drainTurnEvents(ctx, sink, queue)
}

// SetAutoApprove enables or disables per-cluster write auto-approval on the
// session's conversation.
func (r *BuiltinRunner) SetAutoApprove(sessionID, cluster string, approved bool) error {
	if r.opts.ReadOnly != nil && approved && r.opts.ReadOnly(cluster) {
		return errors.New("cannot auto-approve writes on read-only context")
	}
	sess, err := r.getOrCreateSession(sessionID)
	if err != nil {
		return err
	}

	sess.trustMu.Lock()
	defer sess.trustMu.Unlock()

	sess.mu.Lock()
	conv := sess.conv
	sess.mu.Unlock()

	if conv != nil {
		if err := conv.SetAutoApprove(cluster, approved); err != nil {
			return err
		}
	}

	sess.mu.Lock()
	if sess.autoApproved == nil {
		sess.autoApproved = make(map[string]bool)
	}
	sess.autoApproved[cluster] = approved
	sess.mu.Unlock()

	return nil
}

// CloseSession closes and removes the conversation associated with sessionID
// and cancels any watches owned by that session.
func (r *BuiltinRunner) CloseSession(sessionID string) {
	r.mu.Lock()
	sess, ok := r.sessions[sessionID]
	if ok {
		delete(r.sessions, sessionID)
	}
	r.mu.Unlock()

	if r.watchMgr != nil {
		ww := r.watchMgr.List()
		for i := range ww {
			if ww[i].SessionID == sessionID {
				r.watchMgr.Cancel(ww[i].ID)
			}
		}
	}

	if ok {
		sess.closeConversation()
	}
}

// Close closes all hosted conversations and rejects future turns.
func (r *BuiltinRunner) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	sessions := r.sessions
	r.sessions = make(map[string]*builtinSession)
	r.mu.Unlock()

	for _, sess := range sessions {
		sess.closeConversation()
	}
	if r.ownsWatchMgr && r.watchMgr != nil {
		r.watchMgr.Close()
	}

	return nil
}

func (r *BuiltinRunner) getOrCreateSession(sessionID string) (*builtinSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil, agent.ErrClosed
	}
	if sess, ok := r.sessions[sessionID]; ok {
		return sess, nil
	}
	sess := &builtinSession{}
	r.sessions[sessionID] = sess

	return sess, nil
}

func (r *BuiltinRunner) discoverCatalog() *discover.Catalog {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.catalog == nil {
		e := discover.System()
		e.Key, e.Check = provider.Key, provider.Check
		r.catalog = discover.NewCatalog(e)
	}

	return r.catalog
}

func (r *BuiltinRunner) lightModelFor(cfg *config.Agent) func(context.Context) (string, error) {
	if r.opts.LightModel != nil {
		return r.opts.LightModel
	}
	if cfg == nil {
		return nil
	}
	cat := r.discoverCatalog()
	cand := discover.Candidate{
		ID:     "gatekeeper:" + cfg.Provider + ":" + cfg.APIKeyEnv + ":" + cfg.APIKeyCommand,
		Label:  cfg.Provider,
		Config: *cfg,
	}

	return func(ctx context.Context) (string, error) {
		id, err := cat.Light(ctx, &cand)
		if errors.Is(err, discover.ErrNoModel) {
			return "", nil
		}

		return id, err
	}
}

func configMatchesModel(cfg *config.Agent, model string) bool {
	m := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(model), "google/"))
	switch {
	case strings.HasPrefix(m, "claude-"):
		return cfg.Provider == config.AgentProviderAnthropic
	case strings.HasPrefix(m, "gemini-"):
		return cfg.Provider == config.AgentProviderOpenAI &&
			(cfg.Vertex != nil || strings.Contains(strings.ToLower(cfg.BaseURL), "generativelanguage.googleapis.com"))
	case strings.HasPrefix(m, "gpt-"), strings.HasPrefix(m, "o1"), strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return cfg.Provider == config.AgentProviderOpenAI &&
			cfg.Vertex == nil && !strings.Contains(strings.ToLower(cfg.BaseURL), "generativelanguage.googleapis.com")
	default:
		return true
	}
}

func (r *BuiltinRunner) resolveConfig(ctx context.Context, reqModel string) (*config.Agent, error) {
	if r.opts.ConfigErr != nil {
		return nil, r.opts.ConfigErr
	}
	if r.opts.Config != nil {
		c := *r.opts.Config
		if reqModel != "" {
			c.Model = reqModel
		}
		return &c, nil
	}

	r.mu.Lock()
	cached := r.discoveredCfg
	r.mu.Unlock()
	if cached != nil && (reqModel == "" || configMatchesModel(cached, reqModel)) {
		c := *cached
		if reqModel != "" {
			c.Model = reqModel
		}
		return &c, nil
	}

	if !r.discoverEnabled {
		return nil, nil
	}

	find := r.opts.DiscoverFind
	if find == nil {
		find = func(fctx context.Context) []discover.Candidate {
			return discover.Find(fctx, discover.System())
		}
	}
	cc := find(ctx)
	if len(cc) == 0 {
		return nil, nil
	}

	// When a specific model is requested, try candidates matching its model
	// family first (e.g. gemini-* -> VertexGemini/Gemini, claude-* -> Anthropic).
	ordered := cc
	if reqModel != "" {
		var matched, rest []discover.Candidate
		for i := range cc {
			if configMatchesModel(&cc[i].Config, reqModel) {
				matched = append(matched, cc[i])
			} else {
				rest = append(rest, cc[i])
			}
		}
		ordered = slices.Concat(matched, rest)
	}

	var (
		resolved config.Agent
		picked   bool
		lastErr  error
	)
	for i := range ordered {
		cand := ordered[i]
		if reqModel != "" {
			cand.Config.Model = reqModel
		} else if cand.Config.Model == "" {
			resolve := r.opts.DiscoverResolve
			if resolve == nil {
				resolve = r.discoverCatalog().Pick
			}
			choice, err := resolve(ctx, &cand, false)
			if err != nil {
				lastErr = err
				continue
			}
			cand.Config.Model = choice.Model
		}
		if err := cand.Config.Validate(); err != nil {
			lastErr = err
			continue
		}
		resolved = cand.Config
		picked = true
		break
	}
	if !picked {
		return nil, lastErr
	}
	if reqModel == "" {
		r.mu.Lock()
		r.discoveredCfg = &resolved
		r.mu.Unlock()
	}

	c := resolved
	return &c, nil
}

func (r *BuiltinRunner) ensureConversation(ctx context.Context, sess *builtinSession, req *TurnRequest) (agent.Conversation, error) {
	sess.mu.Lock()
	existing := sess.conv
	sess.mu.Unlock()
	if existing != nil {
		return existing, nil
	}

	cfgCopy, err := r.resolveConfig(ctx, req.Model)
	if err != nil {
		return nil, err
	}

	extraTools := slices.Clone(r.opts.ExtraTools)
	if r.watchMgr != nil {
		extraTools = append(extraTools, agent.Named{
			Prefix: "watch",
			Set:    tools.WatchToolSpecsForSession(r.watchMgr, req.SessionID),
		})
	}

	nav := &sessionNavigator{sess: sess}
	deps := agent.Deps{
		Config:           cfgCopy,
		Fleet:            r.opts.Fleet,
		ReadOnly:         r.opts.ReadOnly,
		Aliases:          r.opts.Aliases,
		RootNS:           r.opts.RootNS,
		Navigator:        nav,
		WorkspaceContext: nav.WorkspaceContext,
		Approver:         &sessionApprover{sess: sess},
		Source:           r.opts.Source,
		ExtraTools:       extraTools,
		LightModel:       r.lightModelFor(cfgCopy),
	}

	conv, err := r.opener(ctx, deps)
	if err != nil {
		return nil, err
	}

	sess.trustMu.Lock()
	defer sess.trustMu.Unlock()

	sess.mu.Lock()
	sess.conv = conv
	if req.Model != "" {
		sess.model = req.Model
	}
	var pendingAuto map[string]bool
	if len(sess.autoApproved) > 0 {
		pendingAuto = make(map[string]bool, len(sess.autoApproved))
		for k, v := range sess.autoApproved {
			pendingAuto[k] = v
		}
	}
	sess.mu.Unlock()

	for cluster, approved := range pendingAuto {
		if err := conv.SetAutoApprove(cluster, approved); err != nil {
			slog.Debug("BuiltinRunner unable to apply session auto-approve", slogs.Context, cluster, slogs.Error, err)
		}
	}

	return conv, nil
}

func (r *BuiltinRunner) syncSessionSettings(ctx context.Context, sess *builtinSession, conv agent.Conversation, req *TurnRequest) {
	sess.mu.Lock()
	prevMode := sess.mode
	prevModel := sess.model
	sess.mu.Unlock()

	if req.Mode != "" && req.Mode != prevMode {
		if m, ok := agent.ParseMode(req.Mode); ok {
			if err := conv.SetMode(m); err != nil {
				slog.Debug("BuiltinRunner unable to apply session mode", slogs.Error, err)
			} else {
				sess.mu.Lock()
				sess.mode = req.Mode
				sess.mu.Unlock()
			}
		}
	}

	if req.Model != "" && req.Model != prevModel {
		cfgCopy, err := r.resolveConfig(ctx, req.Model)
		if err == nil && cfgCopy != nil {
			if err := conv.SetModel(agent.ModelOptions{
				Config:     cfgCopy,
				LightModel: r.lightModelFor(cfgCopy),
			}); err != nil {
				slog.Debug("BuiltinRunner unable to apply session model", slogs.Error, agent.ErrorKind(err))
			} else {
				sess.mu.Lock()
				sess.model = req.Model
				sess.mu.Unlock()
			}
		}
	}
}

func (s *builtinSession) setActive(sink TurnSink, wsStore *workspace.Store) {
	s.mu.Lock()
	s.sink = sink
	s.wsStore = wsStore
	s.mu.Unlock()
}

func (s *builtinSession) clearActive() {
	s.mu.Lock()
	s.sink = nil
	s.mu.Unlock()
}

func (s *builtinSession) currentSink() TurnSink {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.sink
}

func (s *builtinSession) currentWorkspaceStore() *workspace.Store {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.wsStore
}

func (s *builtinSession) closeConversation() {
	s.mu.Lock()
	conv := s.conv
	s.conv = nil
	s.mu.Unlock()

	if conv != nil {
		conv.Cancel()
		_ = conv.Close()
	}
}

type sessionNavigator struct {
	sess *builtinSession
}

func (n *sessionNavigator) Navigate(ctx context.Context, target *agent.NavTarget) error {
	store := n.sess.currentWorkspaceStore()
	if store == nil {
		return errors.New("workspace store is not available for this session")
	}

	return remote.NewStoreNavigator(store).Navigate(ctx, target)
}

func (n *sessionNavigator) WorkspaceContext(ctx context.Context) string {
	store := n.sess.currentWorkspaceStore()
	if store == nil {
		return ""
	}

	return remote.NewStoreNavigator(store).WorkspaceContext(ctx)
}

type sessionApprover struct {
	sess *builtinSession
}

func (a *sessionApprover) Approve(ctx context.Context, req *agent.Approval) (agent.Decision, error) {
	sink := a.sess.currentSink()
	if sink == nil {
		return agent.Deny, errors.New("no active turn sink for approval")
	}
	if req == nil {
		return agent.Deny, errors.New("approval request is nil")
	}

	summary := strings.TrimSpace(req.Summary)
	if summary == "" {
		summary = strings.TrimSpace(req.Action.Verb + " " + req.Action.Object)
	}
	if summary == "" {
		summary = req.Tool
	}

	var clusters []string
	if len(req.Action.Clusters) > 0 {
		clusters = slices.Clone(req.Action.Clusters)
	} else if req.Action.Cluster != "" {
		clusters = []string{req.Action.Cluster}
	}

	dec, err := sink.RequestApproval(ctx, sessionlog.ApprovalRequestedPayload{
		Summary:  summary,
		Diff:     req.Detail,
		Clusters: clusters,
		CanTrust: req.CanTrust,
		Verb:     req.Action.Verb,
		Object:   req.Action.Object,
		Reason:   req.Reason,
	})
	if err != nil {
		return agent.Deny, err
	}

	return approvalDecisionToAgent(dec), nil
}

func approvalDecisionToAgent(dec scryv1.ApprovalDecision) agent.Decision {
	switch dec {
	case scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE:
		return agent.ApproveOnce
	case scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT:
		return agent.ApproveContext
	default:
		return agent.Deny
	}
}

// eventQueue decouples Conversation.Subscribe (which must never block) from
// durable TurnSink.Append calls while preserving exact FIFO delivery order.
type eventQueue struct {
	mu     sync.Mutex
	items  []agent.Event
	notify chan struct{}
}

func newEventQueue() *eventQueue {
	return &eventQueue{notify: make(chan struct{}, 1)}
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (q *eventQueue) push(ev agent.Event) {
	q.mu.Lock()
	q.items = append(q.items, ev)
	q.mu.Unlock()

	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *eventQueue) next(ctx context.Context) (agent.Event, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			ev := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			return ev, true
		}
		q.mu.Unlock()
		select {
		case <-q.notify:
		case <-ctx.Done():
			return agent.Event{}, false
		}
	}
}

func drainTurnEvents(ctx context.Context, sink TurnSink, queue *eventQueue) error {
	var (
		assistantText      strings.Builder
		emittedToolCalls   = make(map[int]bool)
		emittedToolResults = make(map[int]bool)
	)

	appendEvent := func(kind sessionlog.EventKind, payload any) {
		if sink == nil {
			return
		}
		_, _ = sink.Append(kind, payload)
	}

	handleToolEntry := func(entry *agent.Entry) {
		if entry == nil || entry.Tool == nil {
			return
		}
		tool := entry.Tool
		if !emittedToolCalls[entry.ID] {
			emittedToolCalls[entry.ID] = true
			// Reset accumulated text on tool-call boundaries so AssistantDone
			// only carries text from the final segment after the last tool call.
			assistantText.Reset()
			appendEvent(sessionlog.EventToolCall, sessionlog.ToolCallPayload{
				CallID: tool.CallID,
				Name:   tool.Tool,
			})
		}
		if isTerminalToolStatus(tool.Status) && !emittedToolResults[entry.ID] {
			emittedToolResults[entry.ID] = true
			output := tool.Detail
			if output == "" {
				output = tool.Note
			}
			appendEvent(sessionlog.EventToolResult, sessionlog.ToolResultPayload{
				CallID:  tool.CallID,
				Name:    tool.Tool,
				Output:  output,
				IsError: tool.Status != agent.ToolDone,
			})
		}
	}

	for {
		ev, ok := queue.next(ctx)
		if !ok {
			return ctx.Err()
		}
		switch ev.Kind {
		case agent.EventEntryAdded:
			switch ev.Entry.Kind {
			case agent.EntryAssistant:
				if ev.Entry.Text != "" {
					assistantText.WriteString(ev.Entry.Text)
					appendEvent(sessionlog.EventAssistantDelta, sessionlog.AssistantDeltaPayload{
						Text: ev.Entry.Text,
					})
				}
			case agent.EntryTool:
				handleToolEntry(&ev.Entry)
			case agent.EntryNotice:
				if ev.Entry.Text != "" {
					appendEvent(sessionlog.EventNotice, sessionlog.NoticePayload{
						Level: "info",
						Text:  ev.Entry.Text,
					})
				}
			case agent.EntryUser:
			}

		case agent.EventTextAppended:
			if ev.Text != "" {
				assistantText.WriteString(ev.Text)
				appendEvent(sessionlog.EventAssistantDelta, sessionlog.AssistantDeltaPayload{
					Text: ev.Text,
				})
			}

		case agent.EventEntryUpdated:
			if ev.Entry.Kind == agent.EntryTool {
				handleToolEntry(&ev.Entry)
			}

		case agent.EventTurnEnded:
			if ev.Err != nil {
				return ev.Err
			}
			if ev.Stop == agent.StopCanceled {
				return context.Canceled
			}
			if ev.Stop == agent.StopError {
				return errors.New("agent turn failed")
			}
			appendEvent(sessionlog.EventAssistantDone, sessionlog.AssistantDonePayload{
				Text:       assistantText.String(),
				StopReason: stopReasonString(ev.Stop),
			})
			return nil

		case agent.EventTurnStarted, agent.EventReset, agent.EventInfoChanged:
		}
	}
}

func isTerminalToolStatus(st agent.ToolStatus) bool {
	switch st {
	case agent.ToolDone, agent.ToolFailed, agent.ToolDenied, agent.ToolRefused, agent.ToolCanceled:
		return true
	default:
		return false
	}
}

func stopReasonString(s agent.StopReason) string {
	switch s {
	case agent.StopEnd:
		return "end_turn"
	case agent.StopToolUse:
		return "tool_use"
	case agent.StopMaxTokens:
		return "max_tokens"
	case agent.StopMaxSteps:
		return "max_steps"
	case agent.StopCanceled:
		return "canceled"
	case agent.StopRefusal:
		return "refusal"
	case agent.StopError:
		return "error"
	default:
		return ""
	}
}
