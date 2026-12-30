// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/discover"
	"github.com/fraser-isbester/scry/internal/agent/tools"
	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/model"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/render"
	"github.com/fraser-isbester/scry/internal/ui"
	"github.com/fraser-isbester/scry/internal/ui/dialog"
	"github.com/fraser-isbester/scry/internal/view/cmd"
)

const (
	errAgentMissing = "the agent is not available in this build"
	agentUsage      = "usage: agent [new | use [provider] | model [id] | mode [safety|auto|danger] | auto [on|off] | trust <context> | untrust <context|all>]"

	// dialogPage is the page of the dialogs of package dialog.
	dialogPage          = "dialog"
	agentResolveTimeout = 30 * time.Second

	agentNoCredentials = "No model credentials were found." //nolint:gosec // G101: names a variable or a command, holds no credential
	agentHowToSetUp    = "Set one of ANTHROPIC_API_KEY, OPENAI_API_KEY or GEMINI_API_KEY,\n" +
		"sign in with `ant auth login`, or with `gcloud auth application-default login`\n" +
		"and a project in GOOGLE_CLOUD_PROJECT for Vertex AI.\n" +
		"Then :agent use. Or configure scry.agent in config.yaml."
)

// agentSession represents one concurrent agent conversation and its panel.
type agentSession struct {
	ID                string
	Config            *config.Agent
	Conv              agent.Conversation
	Panel             *agentPanel
	Cancel            context.CancelFunc
	Summary           string
	Unread            bool
	PromptCount       int
	lastPrompt        string
	summaryGen        int
	remote            bool
	seenOnWatch       bool
	pendingApprovalID string
	// viewedTurnSeq is set while a turn that ended in view may still be marked
	// unread: the daemon does that in a later event, so MarkRead can be early.
	viewedTurnSeq uint64
}

// agentState is what the app keeps of the agent panel. The panel and its
// conversation are made the first time they are asked for.
type agentState struct {
	agentOpen       agent.Opener
	agentPanel      *agentPanel
	agentBody       *agentSplit
	agentWatch      *watch.Manager
	agentSessions   []*agentSession
	activeSessionID string
	agentSeq        int

	// agentQueue and agentUI replace the UI event loop. Tests set them.
	agentQueue func(func())
	agentUI    func(func())

	// agentSummarize overrides light-model tab summary generation in tests.
	agentSummarize func(ctx context.Context, cfg *config.Agent, prompt string) (string, error)
	// quitConfirming prevents stacking duplicate quit-while-busy dialogs.
	quitConfirming bool
	// approvalModalSessionID tracks which session owns the active global
	// approval modal so background tab resolutions never dismiss another tab's
	// modal or steal focus.
	approvalModalSessionID string

	// agentCfg is the model of this session, when picked here rather than in
	// config.yaml. It wins over config.yaml.
	agentCfg *config.Agent
	// agentMode is who approves changes, kept for the conversations to come.
	agentMode agent.Mode
	// agentFinding is set while credentials are looked for.
	agentFinding bool
	// agentFindPick is agentPick when that search was last asked for.
	agentFindPick int
	// agentWant is the candidate the running search is for: see findAgent.
	agentWant string
	// agentFailed is a candidate whose model could not be picked, for :agent model.
	agentFailed *config.Agent
	// agentFind and agentResolve look for credentials and pick a model: they
	// may be slow, and never run on the UI goroutine. Tests set them.
	agentFind    func(ctx context.Context) []discover.Candidate
	agentResolve func(ctx context.Context, c *discover.Candidate, retry bool) (discover.Choice, error)
	// agentModels lists the models of a candidate, off the UI goroutine too.
	agentModels func(ctx context.Context, c *discover.Candidate) (discover.Listing, error)
	// agentCatalog is made on first use: see catalog.
	agentCatalog *discover.Catalog
	// agentPick counts the models chosen: a lookup that ends after another
	// choice was made is dropped.
	agentPick int
	// agentListing is set while the model picker waits for the providers.
	agentListing bool
}

// SetAgentOpener sets how conversations are made. Without one the app has no
// agent panel and no key for it. With one, the panel works without scry.agent
// in the configuration: it looks for credentials in the environment.
func (a *App) SetAgentOpener(op agent.Opener) {
	a.agentOpen = op
	a.bindAgentKeys()
}

func (a *App) bindAgentKeys() {
	if a.agentOpen == nil {
		return
	}
	a.AddActions(ui.NewKeyActionsFromMap(ui.KeyMap{
		tcell.KeyCtrlX: ui.NewSharedKeyAction("Agent", a.agentToggleCmd, false),
		tcell.KeyCtrlY: ui.NewSharedKeyAction("Ask Agent", a.agentAskCmd, false),
	}))
}

// bodyView returns what takes the room between the header and the crumbs.
func (a *App) bodyView() tview.Primitive {
	if a.agentOpen == nil && a.Config.Scry.AgentConfig() == nil && a.Config.Scry.AgentError() == nil {
		return a.Content
	}
	a.agentBody = newAgentSplit(a.Content, nil)
	a.agentBody.moved = a.agentMoved
	a.agentBody.focusColor = func() tcell.Color { return a.Styles.Frame().Status.HighlightColor.Color() }
	rail := newAgentTabRail()
	rail.styles = func() *config.Styles { return a.Styles }
	rail.noIcons = func() bool { return a.Config != nil && a.Config.Scry != nil && a.Config.Scry.UI.NoIcons }
	rail.tabs = a.agentTabs
	rail.drawerOpen = func() bool { return a.agentBody != nil && a.agentBody.shown }
	rail.focusColor = a.agentBody.focusColor
	rail.onClickTab = a.clickAgentTab
	rail.onClickNew = a.newAgentSession
	a.agentBody.rail = rail
	a.EnableMouse(true)

	return a.agentBody
}

// agentFocused tells whether the panel is up and has the keyboard.
func (a *App) agentFocused() bool {
	return a.agentPanel != nil && a.agentBody != nil && a.agentBody.shown && a.agentPanel.HasFocus()
}

// agentTabKey handles Alt-1..Alt-9 to jump directly to an agent tab.
func (a *App) agentTabKey(evt *tcell.EventKey) bool {
	if a.agentBody == nil || a.InCmdMode() || a.Content.IsTopDialog() || a.Main.IsTopDialog() {
		return false
	}
	if evt.Modifiers()&tcell.ModAlt == 0 || evt.Key() != tcell.KeyRune {
		return false
	}
	r := evt.Rune()
	if r < '1' || r > '9' {
		return false
	}
	a.jumpAgentTab(int(r - '0'))

	return true
}

// agentTyping tells whether a key is for the panel: everything typed there
// is text, whatever the application would make of it. Quitting stays.
func (a *App) agentTyping(evt *tcell.EventKey) bool {
	if !a.agentFocused() {
		return false
	}
	switch evt.Key() {
	case tcell.KeyCtrlX, tcell.KeyCtrlC:
		return false
	default:
		return true
	}
}

// focusContent gives the focus to a view, unless the panel has it: the view
// is on top all the same, and gets the focus back with the panel's Esc.
func (a *App) focusContent(c model.Component) {
	if a.agentFocused() {
		return
	}
	a.SetFocus(c)
}

func (a *App) agentToggleCmd(evt *tcell.EventKey) *tcell.EventKey {
	if a.InCmdMode() {
		return evt
	}
	switch {
	case a.agentBody == nil:
	case !a.agentBody.shown:
		a.showAgent(true)
	case !a.agentFocused():
		a.focusAgent()
	default:
		a.hideAgent()
	}

	return nil
}

// agentAskCmd opens and focuses the agent panel cleanly without polluting the
// input box; the agent inspects the current view via current_view.
func (a *App) agentAskCmd(evt *tcell.EventKey) *tcell.EventKey {
	if a.InCmdMode() {
		return evt
	}
	if a.agentBody == nil {
		return nil
	}
	a.showAgent(true)

	return nil
}

func (a *App) agentFlash(l model.FlashLevel, msg string) {
	if a.flashFn != nil {
		a.flashFn(l, msg)

		return
	}
	a.Flash().SetMessage(l, msg)
}

func (a *App) agentQ(f func()) {
	if a.agentQueue != nil {
		a.agentQueue(f)

		return
	}
	a.QueueUpdateDraw(f)
}

// agentOnUI runs f on the UI goroutine, in order with what was queued before.
func (a *App) agentOnUI(f func()) {
	if a.agentUI != nil {
		a.agentUI(f)

		return
	}
	a.Application.QueueUpdateDraw(f)
}

// showAgent brings the panel up, making it first if need be.
func (a *App) showAgent(focus bool) {
	if a.agentBody == nil || !a.ensureAgent() {
		return
	}
	a.agentBody.shown = true
	a.EnableMouse(true)
	if focus || a.agentBody.takeover() {
		a.focusAgent()
	}
}

func (a *App) focusAgent() {
	a.agentBody.panelFocus = true
	if sess := a.activeAgentSession(); sess != nil {
		a.markSessionRead(sess)
	}
	a.SetFocus(a.agentPanel)
	a.Menu().Pin(a.agentPanel.Hints())
}

// agentMoved is what a click does to the menu, which the keys do in focusAgent
// and focusViews: the focus itself was given by the click.
func (a *App) agentMoved(toPanel bool) {
	if toPanel && a.agentPanel != nil {
		a.Menu().Pin(a.agentPanel.Hints())

		return
	}
	a.Menu().Pin(nil)
	if top := a.Content.Top(); top != nil {
		a.Menu().HydrateMenu(top.Hints())
	}
}

// focusViews gives the keyboard back to the views.
func (a *App) focusViews() {
	if a.agentBody != nil {
		a.agentBody.panelFocus = false
	}
	a.Menu().Pin(nil)
	if top := a.Content.Top(); top != nil {
		a.SetFocus(top)
		a.Menu().HydrateMenu(top.Hints())
	}
}

// hideAgent takes the panel off the screen. The conversation goes on.
func (a *App) hideAgent() {
	if a.agentBody == nil {
		return
	}
	a.agentBody.shown = false
	a.restoreMouse()
	a.focusViews()
}

// restoreMouse puts mouse capture back to the configured setting once the
// panel stops needing its own, unless the persistent tab rail is active.
func (a *App) restoreMouse() {
	if a.agentBody != nil && a.agentBody.rail != nil {
		return
	}
	if a.Config != nil && a.Config.Scry != nil {
		a.EnableMouse(a.Config.Scry.UI.EnableMouse)
	}
}

// agentRepin shows the hints of the panel again, if it has the keyboard.
func (a *App) agentRepin() {
	if a.agentFocused() {
		a.Menu().Pin(a.agentPanel.Hints())
	}
}

// agentEscape is Esc in the panel: back to the views, or away if they are not in sight.
func (a *App) agentEscape() {
	if a.agentBody.takeover() {
		a.hideAgent()

		return
	}
	a.focusViews()
}

// agentCycle is Ctrl-O: the next width of the panel.
func (a *App) agentCycle() {
	a.agentBody.preset = (a.agentBody.preset + 1) % numPresets
	a.agentFlash(model.FlashInfo, "agent panel: "+a.agentBody.preset.String())
	if a.agentBody.takeover() {
		a.focusAgent()
	}
}

// findAgentSession returns the concurrent session with the given ID, or nil.
func (a *App) findAgentSession(id string) *agentSession {
	if id == "" {
		return nil
	}
	for _, s := range a.agentSessions {
		if s.ID == id {
			return s
		}
	}

	return nil
}

// handleWatchFire routes a fired watch event to its owning agent session,
// falling back to the active panel if the watch has no owner or its session
// was closed.
//
//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (a *App) handleWatchFire(ev watch.FireEvent) {
	owner := a.findAgentSession(ev.SessionID)
	var targetPanel *agentPanel
	if owner != nil {
		targetPanel = owner.Panel
	} else {
		targetPanel = a.agentPanel
		owner = a.activeAgentSession()
	}
	if targetPanel == nil {
		return
	}
	msg := fmt.Sprintf("watch %s: %s", ev.Label, ev.Reason)
	switch {
	case ev.TimedOut, ev.Action == watch.ActionTriage:
		a.agentFlash(model.FlashWarn, "watch triage: "+msg)
		divider := fmt.Sprintf("── ◉ Watch fired: %s (%s) ──", ev.Label, ev.Reason)
		if a.Config.Scry.UI.NoIcons {
			divider = fmt.Sprintf("-- * Watch fired: %s (%s) --", ev.Label, ev.Reason)
		}
		verb := "fired"
		if ev.TimedOut {
			verb = "timed out"
		}
		prompt := fmt.Sprintf("Watch %q %s (%s). Investigate what happened and explain concisely.", ev.Label, verb, ev.Reason)
		if ev.Cluster != "" {
			// A watch is about its own cluster: the triage must not widen to the fleet.
			prompt = fmt.Sprintf("Watch %q on cluster %s %s (%s). Investigate what happened there and explain concisely.", ev.Label, ev.Cluster, verb, ev.Reason)
		}
		targetPanel.queueTriage(divider, prompt)
	default:
		a.agentFlash(model.FlashInfo, msg)
		notice := fmt.Sprintf("◉ Watch fired: %s (%s)", ev.Label, ev.Reason)
		if a.Config.Scry.UI.NoIcons {
			notice = fmt.Sprintf("* Watch fired: %s (%s)", ev.Label, ev.Reason)
		}
		targetPanel.addNotice(agent.NoticeInfo, notice)
	}
	if owner != nil {
		drawerOpen := a.agentBody != nil && a.agentBody.shown
		if !drawerOpen || a.activeSessionID != owner.ID {
			owner.Unread = true
		}
	}
}

// ensureWatchManager lazily creates the shared watch.Manager for the app.
func (a *App) ensureWatchManager() *watch.Manager {
	if a.agentWatch != nil {
		return a.agentWatch
	}
	var wm *watch.Manager
	wopts := &watch.Options{
		OnFire: func(ev watch.FireEvent) {
			a.agentQ(func() {
				if a.agentWatch != wm {
					return
				}
				a.handleWatchFire(ev)
			})
		},
	}
	if a.fleet != nil {
		wopts.K8sEvents = watch.NewFleetK8sEventSource(a.fleet)
		wopts.K8sConditions = watch.NewFleetK8sConditionChecker(a.fleet)
		wopts.Prom = watch.NewFleetPromEvaluator(a.fleet)
	}
	wm = watch.NewManager(wopts)
	a.agentWatch = wm

	return wm
}

// ensureAgent makes the panel, with a conversation or with the reason there is none.
func (a *App) ensureAgent() bool {
	if a.agentPanel != nil {
		return true
	}

	return a.createAgentSession()
}

// createAgentSession spawns a new concurrent agentSession and makes it active.
func (a *App) createAgentSession() bool {
	rc, wsID, rctx := a.remoteAttachment()
	hasRemote := rc != nil && rc.Agent() != nil
	if hasRemote {
		if cfg, err := a.agentConfig(); err == nil && cfg != nil {
			return a.createRemoteAgentSession(rctx, rc, wsID)
		}
	}
	if !hasRemote && a.agentOpen == nil {
		a.agentFlash(model.FlashErr, errAgentMissing)

		return false
	}
	a.agentSeq++
	id := fmt.Sprintf("agent-%d", a.agentSeq)
	host := a.newAgentHost()
	var conv agent.Conversation
	var cancel context.CancelFunc
	var sessCfg *config.Agent
	switch cfg, err := a.agentConfig(); {
	case err != nil:
		host.problem = err.Error()
	case cfg == nil:
		host.status = "Looking for model credentials…"
		a.findAgent("")
	default:
		sessCfg = cfg
		ctx, cxl := context.WithCancel(context.Background())
		wm := a.ensureWatchManager()
		deps := a.agentDeps()
		deps.Config = cfg
		deps.ExtraTools = append(deps.ExtraTools, agent.Named{Prefix: "watch", Set: tools.WatchToolSpecsForSession(wm, id)})
		c, err := a.agentOpen(ctx, deps)
		if err != nil {
			cxl()
			host.problem = err.Error()
			if a.agentCfg != nil {
				host.fix = "Pick another model with :agent use."
			}
			break
		}
		conv, cancel = c, cxl
		if err := c.SetMode(a.agentMode); err != nil {
			a.agentFlash(model.FlashErr, "agent: back to safety mode: "+err.Error())
			_ = a.applyMode(agent.ModeSafety)
		}
	}
	p := newAgentPanel(host, conv)
	a.Styles.AddListener(p)

	sess := &agentSession{
		ID:     id,
		Config: sessCfg,
		Conv:   conv,
		Panel:  p,
		Cancel: cancel,
	}
	a.bindAgentHost(host, sess)

	a.agentSessions = append(a.agentSessions, sess)
	a.activeSessionID = id
	a.agentPanel = p
	if a.agentBody != nil {
		a.agentBody.panel = p
	}

	return true
}

// bindAgentHost ties the callbacks of a panel to its session.
func (a *App) bindAgentHost(host *agentHost, sess *agentSession) {
	host.onPrompt = func(prompt string) { onAgentPrompt(sess, prompt) }
	host.onTurnEnd = func(stop agent.StopReason) { a.onAgentTurnEnd(sess, stop) }
	host.onFocus = func() { sess.Unread = false }
	host.tabInfo = func() (int, string) { return a.agentSessionTabInfo(sess) }
	host.tabs = a.agentTabs
	host.selectTab = a.jumpAgentTab
	host.nextTab = func() { a.cycleAgentTab(1) }
	host.prevTab = func() { a.cycleAgentTab(-1) }
	host.closeSession = a.closeActiveAgentTab
}

// newAgentSession spawns a new concurrent session and switches the active panel
// to it while previous sessions keep running in the background.
func (a *App) newAgentSession() {
	if a.agentBody == nil {
		return
	}
	if !a.createAgentSession() {
		return
	}
	a.agentBody.shown = true
	a.focusAgent()
	label := a.activeSessionID
	if sess := a.activeAgentSession(); sess != nil {
		if idx, _ := a.agentSessionTabInfo(sess); idx > 0 {
			label = fmt.Sprintf("Agent #%d", idx)
		}
	}
	a.agentFlash(model.FlashInfo, "agent: started "+label)
}

// listAgentSessions returns a snapshot of all concurrent agent sessions
// formatted for the :agents view.
func (a *App) listAgentSessions() []*render.AgentEntry {
	watchCnt := a.watchCount()
	if rc, _, _ := a.remoteAttachment(); rc != nil {
		watchCnt = len(a.listWatches())
	}
	out := make([]*render.AgentEntry, 0, len(a.agentSessions))
	for _, s := range a.agentSessions {
		status := agentStatusIdle
		modelName := "-"
		toolsCnt := 0
		activity := agentStatusIdle
		switch {
		case s.Conv == nil:
			status = "unavailable"
			activity = "no conversation"
		case s.Panel != nil && s.Panel.Busy():
			status = "running"
			activity, _ = s.Panel.state()
		}
		if s.Panel != nil {
			if s.Panel.info.Model != "" {
				modelName = s.Panel.info.Model
			}
			toolsCnt = s.Panel.tools
		}
		out = append(out, &render.AgentEntry{
			Session:  s.ID,
			Status:   status,
			Model:    modelName,
			Tools:    fmt.Sprintf("%d", toolsCnt),
			Watches:  fmt.Sprintf("%d", watchCnt),
			Activity: activity,
			Active:   s.ID == a.activeSessionID,
		})
	}

	return out
}

// switchAgentSession switches the active panel to the session with the given ID.
func (a *App) switchAgentSession(id string) bool {
	for _, s := range a.agentSessions {
		if s.ID != id {
			continue
		}
		a.activeSessionID = s.ID
		a.agentPanel = s.Panel
		if s.Conv != nil {
			a.agentMode = s.Conv.Info().Mode
		}
		if a.agentBody != nil {
			a.agentBody.panel = s.Panel
			a.agentBody.shown = true
		}
		a.focusAgent()

		return true
	}

	return false
}

// focusAgentSession implements the :agents view provider interface.
func (a *App) focusAgentSession(id string) error {
	if !a.switchAgentSession(id) {
		return fmt.Errorf("agent session %q not found", id)
	}

	return nil
}

// closeAgentSession closes a single concurrent session by ID. For remote
// daemon-hosted sessions, it also closes the session on scry serve.
func (a *App) closeAgentSession(id string) error {
	s := a.findAgentSession(id)
	if s == nil {
		return fmt.Errorf("agent session %q not found", id)
	}
	if s.remote {
		if err := a.closeRemoteSessionOnDaemon(id); err != nil {
			return err
		}
	}

	return a.removeLocalAgentSession(id)
}

// removeLocalAgentSession tears down a single local session panel and its
// conversation handle without closing the session on a remote daemon.
func (a *App) removeLocalAgentSession(id string) error {
	idx := -1
	for i, s := range a.agentSessions {
		if s.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("agent session %q not found", id)
	}
	s := a.agentSessions[idx]
	wasActive := a.activeSessionID == id
	if wasActive && a.agentFocused() {
		a.focusViews()
	}
	if s.Panel != nil {
		a.Styles.RemoveListener(s.Panel)
		s.Panel.Close()
	}
	if s.Conv != nil {
		_ = s.Conv.Close()
	}
	if s.Cancel != nil {
		s.Cancel()
	}
	a.agentSessions = append(a.agentSessions[:idx], a.agentSessions[idx+1:]...)

	if wasActive {
		if len(a.agentSessions) > 0 {
			next := a.agentSessions[len(a.agentSessions)-1]
			a.activeSessionID = next.ID
			a.agentPanel = next.Panel
			if next.Conv != nil {
				a.agentMode = next.Conv.Info().Mode
			}
			if a.agentBody != nil {
				a.agentBody.panel = next.Panel
			}
		} else {
			a.activeSessionID = ""
			a.agentPanel = nil
			if a.agentBody != nil {
				a.agentBody.panel = nil
				a.agentBody.shown = false
			}
			a.restoreMouse()
		}
	}

	return nil
}

// listWatches returns all active background watches formatted for the :watches view.
func (a *App) listWatches() []*render.WatchEntry {
	if rc, _, _ := a.remoteAttachment(); rc != nil && rc.Agent() != nil {
		return a.listRemoteWatches(rc)
	}
	if a.agentWatch == nil {
		return nil
	}
	raw := a.agentWatch.List()
	out := make([]*render.WatchEntry, 0, len(raw))
	for i := range raw {
		w := &raw[i]
		target := w.Name
		if w.Namespace != "" && target != "" {
			target = w.Namespace + "/" + target
		} else if w.Namespace != "" {
			target = w.Namespace
		}
		if w.Expr != "" {
			target = w.Expr
		}
		if target == "" {
			target = "-"
		}
		cluster := w.Cluster
		if cluster == "" {
			cluster = "default"
		}
		exp := noneLabel
		if !w.ExpiresAt.IsZero() {
			exp = time.Until(w.ExpiresAt).Truncate(time.Second).String()
		}
		out = append(out, &render.WatchEntry{
			ID:      w.ID,
			Label:   w.Label,
			Kind:    string(w.Kind),
			Cluster: cluster,
			Target:  target,
			Action:  string(w.OnFire),
			Expires: exp,
		})
	}

	return out
}

// cancelWatch cancels an active background watch by ID.
func (a *App) cancelWatch(id string) error {
	if rc, _, _ := a.remoteAttachment(); rc != nil && rc.Agent() != nil {
		return a.cancelRemoteWatch(rc, id)
	}
	if a.agentWatch == nil || !a.agentWatch.Cancel(id) {
		return fmt.Errorf("watch %q not found", id)
	}

	return nil
}

// watchCount returns the number of active background watches without blocking
// the UI draw loop. When attached to a remote daemon, it returns the cached
// remote watch count refreshed from AgentService.ListWatches.
func (a *App) watchCount() int {
	if rc, _, _ := a.remoteAttachment(); rc != nil && rc.Agent() != nil {
		return int(a.remoteWatchCnt.Load())
	}
	if a.agentWatch == nil {
		return 0
	}
	return a.agentWatch.Count()
}

// closeAgent drops all sessions, panels, conversations, and watches.
func (a *App) closeAgent() {
	if a.agentFocused() {
		a.focusViews()
	}
	for _, s := range a.agentSessions {
		if s.Panel != nil {
			a.Styles.RemoveListener(s.Panel)
			s.Panel.Close()
		}
		if s.Conv != nil {
			_ = s.Conv.Close()
		}
		if s.Cancel != nil {
			s.Cancel()
		}
	}
	a.agentSessions = nil
	a.activeSessionID = ""
	if a.agentWatch != nil {
		a.agentWatch.Close()
		a.agentWatch = nil
	}
	a.agentPanel = nil
	if a.agentBody != nil {
		a.agentBody.panel = nil
	}
}

func (a *App) newAgentHost() *agentHost {
	h := &agentHost{
		styles:    a.Styles,
		noIcons:   a.Config.Scry.UI.NoIcons,
		cluster:   a.agentTag,
		flash:     a.agentFlash,
		queue:     a.agentQ,
		leave:     a.agentEscape,
		hints:     a.agentRepin,
		finished:  func() { a.slimHeader().Pulse(ui.PulseGood) },
		preset:    a.agentCycle,
		tickEvery: agentSpinEvery,
	}
	if c, _ := a.agentConfig(); c != nil {
		h.auditPath = c.AuditLog
	}
	h.review = a.reviewApproval
	h.cycleMode = func() { a.agentSetMode(a.agentMode.Next()) }
	h.newSession = a.newAgentSession
	h.slash = a.agentSlashCmd
	h.slashCmds = agentSlashSpecs()
	h.words = a.agentWords
	h.watchCount = a.watchCount

	return h
}

// agentConfig is the model of the session: the one picked with :agent use,
// else config.yaml's. Nil and no error means there is none yet.
func (a *App) agentConfig() (*config.Agent, error) {
	if a.agentCfg != nil {
		c := *a.agentCfg
		return &c, nil
	}
	if err := a.Config.Scry.AgentError(); err != nil {
		return nil, err
	}

	return a.Config.Scry.AgentConfig(), nil
}

// agentTag tells how a cluster is shown in the panel: as everywhere else, by
// its alias and in its color.
func (a *App) agentTag(contextName string) (label string, color tcell.Color) {
	label = a.clusterLabel(contextName)
	if c := a.clusterColor(contextName); c != "" {
		color = tcell.GetColor(c)
	}

	return label, color
}

func (a *App) agentDeps() agent.Deps {
	cfg, _ := a.agentConfig()

	return agent.Deps{
		Config:           cfg,
		Fleet:            appFleet{a},
		ReadOnly:         a.Config.IsReadOnlyFor,
		Aliases:          func() map[string]string { return a.Config.FleetSelection().Aliases },
		RootNS:           a.istioRootNS(),
		View:             viewSource{a},
		WorkspaceContext: a.workspaceContext,
		Navigator:        a,
		Approver:         panelApprover{a},
		Source:           "panel",
		LightModel:       a.agentLightModel(cfg),
	}
}

// ------------------------------------------------------------------- :agent

// agentCmd runs `:agent [new | use [provider] | model [id] | mode [name] | auto [on|off] | trust ctx | untrust ctx|all]`.
func (a *App) agentCmd(p *cmd.Interpreter) {
	if a.agentBody == nil {
		a.agentFlash(model.FlashErr, errAgentMissing)

		return
	}
	args := strings.Fields(p.Args())
	switch {
	case len(args) == 0:
		a.showAgent(true)
	case args[0] == cmdNew && len(args) == 1:
		a.newAgentSession()
	case args[0] == "use" && len(args) <= 2:
		want := "?"
		if len(args) == 2 {
			want = args[1]
		}
		a.showAgent(true)
		a.findAgent(want)
	case args[0] == cmdModel && len(args) == 1:
		a.agentPickModel()
	case args[0] == cmdModel && len(args) == 2:
		a.agentModel(args[1])
	case args[0] == cmdMode && len(args) <= 2 && a.agentModeCmd(strings.Join(args[1:], "")):
	case args[0] == clipboardModeAuto && len(args) <= 2 && a.agentAutoCmd(strings.Join(args[1:], "")):
	case args[0] == "trust" && len(args) == 2:
		a.agentTrust(args[1], true)
	case args[0] == "untrust" && len(args) == 2:
		a.agentTrust(args[1], false)
	case args[0] == cmdPerms && len(args) == 1:
		a.agentPermsCmd()
	default:
		a.agentFlash(model.FlashErr, agentUsage)
	}
}

const (
	cmdNew   = "new"
	cmdPerms = "perms"
	cmdModel = "model"
)

// agentSlash is a slash command of the agent panel. The dispatcher, the usage
// and the hints shown while typing all read agentSlashCmds, so a command cannot
// be added without its hint.
type agentSlash struct {
	slashSpec
	run func(a *App, rest string)
}

// agentSlashCmds is built on each call rather than held in a var: its entries
// reach agentSlashCmd again, which Go refuses as an initialization cycle.
func agentSlashCmds() []agentSlash {
	return []agentSlash{
		{slashSpec{cmdNew, "", "start a new conversation"}, func(a *App, _ string) { a.newAgentSession() }},
		{slashSpec{cmdModel, "[id]", "pick a model, or switch to one"}, func(a *App, rest string) {
			if rest == "" {
				a.agentPickModel()
				return
			}
			a.agentModel(rest)
		}},
		{slashSpec{"use", "[provider]", "pick the provider to talk to"}, func(a *App, rest string) {
			want := "?"
			if rest != "" {
				want = rest
			}
			a.showAgent(true)
			a.findAgent(want)
		}},
		{slashSpec{cmdMode, "[safety|auto|danger]", "show or set when changes ask first"}, func(a *App, rest string) {
			if !a.agentModeCmd(rest) {
				a.agentFlash(model.FlashErr, "usage: /mode [safety|auto|danger]")
			}
		}},
		{slashSpec{clipboardModeAuto, "[on|off]", "switch between auto and safety mode"}, func(a *App, rest string) {
			if !a.agentAutoCmd(strings.ToLower(rest)) {
				a.agentFlash(model.FlashErr, "usage: /auto [on|off]")
			}
		}},
		{slashSpec{"trust", "<ctx>", "let changes to a context go without asking"}, func(a *App, rest string) {
			if rest == "" {
				a.agentFlash(model.FlashErr, "usage: /trust <context>")
				return
			}
			a.agentTrust(rest, true)
		}},
		{slashSpec{"untrust", "<ctx|all>", "ask again before changes to a context"}, func(a *App, rest string) {
			if rest == "" {
				a.agentFlash(model.FlashErr, "usage: /untrust <context|all>")
				return
			}
			a.agentTrust(rest, false)
		}},
		{slashSpec{cmdPerms, "", "show what the agent may change, and check access"}, func(a *App, _ string) { a.agentPermsCmd() }},
		{slashSpec{"prom", "<query>", "run a PromQL query and summarize it"}, func(a *App, rest string) {
			if rest == "" {
				a.agentFlash(model.FlashErr, "usage: /prom <promql-query>")
				return
			}
			if a.agentPanel == nil || a.agentPanel.Conversation() == nil {
				a.agentFlash(model.FlashErr, "agent: no active conversation")
				return
			}
			a.agentPanel.submit("Run this PromQL query and summarize the results: " + rest)
		}},
		{slashSpec{"watches", "", "list the active watches"}, func(a *App, _ string) { a.agentWatchesCmd() }},
		{slashSpec{"report-bug", "[note]", "draft a redacted bug report and file a GitHub issue"}, func(a *App, rest string) { a.agentReportBugCmd(rest) }},
		{slashSpec{"help", "", "list the slash commands"}, func(a *App, _ string) { a.agentHelpCmd() }},
	}
}

// agentSlashSpecs returns what the input needs to hint the slash commands.
func agentSlashSpecs() []slashSpec {
	cc := agentSlashCmds()
	ss := make([]slashSpec, 0, len(cc))
	for _, c := range cc {
		ss = append(ss, c.slashSpec)
	}

	return ss
}

func agentSlashUsage() string {
	ff := make([]string, 0, len(agentSlashCmds()))
	for _, s := range agentSlashSpecs() {
		ff = append(ff, s.form())
	}

	return "slash commands: " + strings.Join(ff, ", ")
}

// agentSlashHelp lists the slash commands, one a line, each with what it does.
// The transcript wraps at spaces and does not keep columns, so a dash, not
// padding, sets the command apart.
func agentSlashHelp() string {
	var b strings.Builder
	b.WriteString("Slash commands:")
	for _, s := range agentSlashSpecs() {
		fmt.Fprintf(&b, "\n%s — %s", s.form(), s.desc)
	}

	return b.String()
}

// agentHelpCmd prints the slash commands into the transcript, where they stay
// to be read. It costs no tokens: the model never sees them.
func (a *App) agentHelpCmd() {
	if a.agentPanel == nil {
		a.agentFlash(model.FlashInfo, agentSlashUsage())

		return
	}
	a.agentPanel.addNotice(agent.NoticeInfo, agentSlashHelp())
}

// agentSlashCmd handles slash commands typed directly into the agent panel input.
func (a *App) agentSlashCmd(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return false
	}
	cmdName := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
	for _, c := range agentSlashCmds() {
		if c.name == cmdName {
			c.run(a, rest)

			return true
		}
	}
	a.agentFlash(model.FlashErr, "unknown slash command: /"+cmdName+" — /help lists them")

	return true
}

// agentReportBugCmd asks the active agent conversation to draft a redacted bug
// report and file it via the report_bug tool.
func (a *App) agentReportBugCmd(note string) {
	if a.agentPanel == nil || a.agentPanel.Conversation() == nil {
		a.agentFlash(model.FlashErr, "agent: no active conversation")

		return
	}
	a.agentPanel.submit(buildReportBugPrompt(note, a.version))
}

const reportBugPromptPrefix = "The user ran /report-bug"

func buildReportBugPrompt(note, version string) string {
	ver := strings.TrimSpace(version)
	if ver == "" {
		ver = "unknown"
	}
	var b strings.Builder
	b.WriteString(reportBugPromptPrefix)
	if n := strings.TrimSpace(note); n != "" {
		fmt.Fprintf(&b, " with note: %q", n)
	}
	b.WriteString(".\n\n")
	b.WriteString("Please:\n")
	b.WriteString("1. Analyze the recent conversation, any errors, and the current Scry context to understand the bug.\n")
	fmt.Fprintf(&b, "2. Draft a concise bug report with: Title, Summary, Steps to Reproduce, Expected vs Actual behavior, "+
		"and Environment (Scry %s, %s/%s).\n", ver, runtime.GOOS, runtime.GOARCH)
	b.WriteString("3. STRICTLY REDACT ALL USER PRIVATE CONTEXT before filing: replace every real cluster name, kube context, namespace, " +
		"pod/service/deployment/resource name, IP address, hostname, URL, secret, token, email address, and local file path with " +
		"generic placeholders such as <cluster>, <namespace>, <workload>, <ip>, <host>, <url>, <path>.\n")
	b.WriteString("4. Call the `report_bug` tool with the redacted `title` and `body`. The user is shown the report and asked to approve it. " +
		"If filing fails or `gh` is unavailable, display the full formatted markdown report in your response so the user can copy it.")

	return b.String()
}

// agentWatchesCmd deterministically lists active watches into the panel
// transcript without consuming any LLM tokens.
func (a *App) agentWatchesCmd() {
	watches := a.listWatches()
	if len(watches) == 0 {
		if a.agentPanel != nil {
			a.agentPanel.addNotice(agent.NoticeInfo, "No active watches.")
		} else {
			a.agentFlash(model.FlashInfo, "No active watches.")
		}

		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Active watches (%d):", len(watches))
	for _, w := range watches {
		fmt.Fprintf(&b, "\n  %s | %s (%s) | %s | %s | on_fire=%s | exp=%s",
			w.ID, w.Label, w.Kind, w.Cluster, w.Target, w.Action, w.Expires)
	}
	if a.agentPanel != nil {
		a.agentPanel.addNotice(agent.NoticeInfo, b.String())
	} else {
		a.agentFlash(model.FlashInfo, b.String())
	}
}

// agentPermsCmd summarizes the agent's current write/auto-approval permissions
// and runs a fleet RBAC/telemetry preflight deterministically (0 LLM tokens),
// printing the result into the panel transcript.
func (a *App) agentPermsCmd() {
	var autoSummary string
	switch {
	case a.agentPanel == nil || a.agentPanel.Conversation() == nil:
		autoSummary = a.agentMode.String() + " mode (no active conversation)"
	default:
		info := a.agentPanel.Conversation().Info()
		if !info.WritesEnabled {
			autoSummary = "read-only (writes disabled)"
		} else {
			parts := []string{info.Mode.String() + " mode: " + modeText(info.Mode)}
			if len(info.AutoApproved) > 0 {
				parts = append(parts, "trusted: "+strings.Join(info.AutoApproved, ", "))
			} else {
				parts = append(parts, "trusted: none")
			}
			autoSummary = strings.Join(parts, " · ")
		}
	}

	fl := a.Fleet()
	if fl == nil {
		msg := "Permissions: " + autoSummary
		if a.agentPanel != nil {
			a.agentPanel.addNotice(agent.NoticeInfo, msg)
		} else {
			a.agentFlash(model.FlashInfo, msg)
		}

		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		report := fleet.CheckPermissions(ctx, fl, &fleet.PermOptions{Timeout: 5 * time.Second})
		msg := "Permissions: " + autoSummary + "\n" + report.Summary()
		a.agentOnUI(func() {
			if a.agentPanel != nil {
				a.agentPanel.addNotice(agent.NoticeInfo, msg)
			} else {
				a.agentFlash(model.FlashInfo, strings.ReplaceAll(msg, "\n", "; "))
			}
		})
	}()
}

func (a *App) agentTrust(name string, on bool) {
	if !a.ensureAgent() {
		return
	}
	conv := a.agentPanel.Conversation()
	if conv == nil {
		a.agentFlash(model.FlashErr, "the agent is not running: "+a.agentPanel.host.problem)

		return
	}
	if !on && name == "all" {
		for _, c := range conv.Info().AutoApproved {
			_ = conv.SetAutoApprove(c, false)
		}
		a.agentFlash(model.FlashInfo, "agent: no cluster is trusted any more")

		return
	}
	ctxName := a.contextOfLabel(name)
	if err := conv.SetAutoApprove(ctxName, on); err != nil {
		a.agentFlash(model.FlashErr, err.Error())

		return
	}
	if on {
		a.agentFlash(model.FlashWarn, fmt.Sprintf(
			"agent: writes to %s run without asking, until this conversation ends. Trust does not cover deletes and exec", a.clusterLabel(ctxName)))

		return
	}
	a.agentFlash(model.FlashInfo, fmt.Sprintf("agent: writes to %s ask first", a.clusterLabel(ctxName)))
}

// contextOfLabel returns the context a cluster alias stands for. Anything else
// is taken as a context name already.
func (a *App) contextOfLabel(name string) string {
	for ctxName, alias := range a.Config.FleetSelection().Aliases {
		if alias == name {
			return ctxName
		}
	}

	return name
}

// ------------------------------------------------------------- fleet and view

// appFleet is the fleet of the app, as the agent sees it.
type appFleet struct{ a *App }

func (f appFleet) Sessions() []*fleet.Session {
	if fl := f.a.fleet; fl != nil {
		return fl.Sessions()
	}

	return nil
}

func (f appFleet) Get(n fleet.ClusterName) (*fleet.Session, bool) {
	if fl := f.a.fleet; fl != nil {
		return fl.Get(n)
	}

	return nil, false
}

func (f appFleet) Current() *fleet.Session { return f.a.currentSession() }

// viewSource tells the agent what the user is looking at.
type viewSource struct{ a *App }

// Snapshot implements agent.ViewSource.
func (v viewSource) Snapshot(ctx context.Context) (agent.ViewSnapshot, error) {
	res := make(chan agent.ViewSnapshot, 1)
	v.a.agentOnUI(func() { res <- v.a.viewSnapshot() })
	select {
	case s := <-res:
		return s, nil
	case <-ctx.Done():
		return agent.ViewSnapshot{}, ctx.Err()
	}
}

func (a *App) viewSnapshot() agent.ViewSnapshot {
	snap := a.contextSnapshot()
	return snap.ViewSnapshot()
}

// Navigate implements agent.Navigator. When attached to a remote scry core
// server, it dispatches through remote.WorkspaceNavigator over gRPC so the
// server's Workspace FSM transitions and projects back via WatchWorkspace.
// Otherwise it validates and transitions through the local WorkspaceStore via
// remote.StoreNavigator and projects the resulting state onto the UI goroutine.
func (a *App) Navigate(ctx context.Context, target *agent.NavTarget) error {
	a.wsMu.RLock()
	rnav := a.remoteNav
	a.wsMu.RUnlock()
	if rnav != nil {
		return rnav.Navigate(ctx, target)
	}

	store := a.WorkspaceStore()
	if err := remote.NewStoreNavigator(store).Navigate(ctx, target); err != nil {
		return err
	}

	return a.applyWorkspaceStateSync(ctx, store.Snapshot(), target)
}

func normalizeNavNamespace(ns string) string {
	ns = strings.TrimSpace(ns)
	switch strings.ToLower(ns) {
	case client.NamespaceAll, client.ClusterScope, client.NotNamespaced, "all-namespaces":
		return client.NamespaceAll
	default:
		return ns
	}
}

// parseNavResource parses a resource reference in one of four forms:
//   - kind/namespace/name (e.g. "deployment/prod/api")
//   - kind/name           (e.g. "deployment/api", using namespace arg or active ns)
//   - namespace/name      (e.g. "prod/api-0", defaulting to pod)
//   - name                (e.g. "api-0", defaulting to pod + namespace arg or active ns)
func (a *App) parseNavResource(resource, namespace string) (*client.GVR, string, error) {
	resource = strings.TrimSpace(resource)
	if resource == "" {
		return nil, "", fmt.Errorf("resource is required (e.g. deployment/<name> or pod/<name>)")
	}

	parts := strings.Split(resource, "/")
	var (
		gvr  *client.GVR
		ns   string
		name string
	)
	switch len(parts) {
	case 1:
		gvr = client.PodGVR
		ns = namespace
		name = strings.TrimSpace(parts[0])
	case 2:
		p0 := strings.TrimSpace(parts[0])
		p1 := strings.TrimSpace(parts[1])
		if resolved, ok := a.resolveNavGVR(p0); ok {
			gvr = resolved
			ns = namespace
			name = p1
		} else {
			gvr = client.PodGVR
			ns = p0
			name = p1
		}
	case 3:
		p0 := strings.TrimSpace(parts[0])
		resolved, ok := a.resolveNavGVR(p0)
		if !ok {
			return nil, "", fmt.Errorf("unknown resource kind %q", p0)
		}
		gvr = resolved
		ns = strings.TrimSpace(parts[1])
		name = strings.TrimSpace(parts[2])
	default:
		return nil, "", fmt.Errorf("invalid resource reference %q", resource)
	}

	if name == "" {
		return nil, "", fmt.Errorf("invalid resource reference %q: name is empty", resource)
	}

	if isClusterScopedNavGVR(gvr) {
		return gvr, name, nil
	}

	ns = normalizeNavNamespace(ns)
	if ns == "" || ns == client.NamespaceAll {
		if a != nil && a.Config != nil {
			if active := normalizeNavNamespace(a.Config.ActiveNamespace()); active != "" && active != client.NamespaceAll {
				ns = active
			}
		}
	}
	if ns == "" || ns == client.NamespaceAll {
		ns = client.DefaultNamespace
	}

	return gvr, ns + "/" + name, nil
}

func (a *App) resolveNavGVR(kind string) (*client.GVR, bool) {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case "pod", "pods", "po":
		return client.PodGVR, true
	case "deployment", "deployments", "deploy", "dp":
		return client.DpGVR, true
	case "statefulset", "statefulsets", "sts":
		return client.StsGVR, true
	case "daemonset", "daemonsets", "ds":
		return client.DsGVR, true
	case "replicaset", "replicasets", "rs":
		return client.RsGVR, true
	case "service", "services", "svc":
		return client.SvcGVR, true
	case "job", "jobs":
		return client.JobGVR, true
	case "cronjob", "cronjobs", "cj":
		return client.CjGVR, true
	case "configmap", "configmaps", "cm":
		return client.CmGVR, true
	case "secret", "secrets", "sec":
		return client.SecGVR, true
	case "serviceaccount", "serviceaccounts", "sa":
		return client.SaGVR, true
	case "node", "nodes", "no":
		return client.NodeGVR, true
	case "namespace", "namespaces", "ns":
		return client.NsGVR, true
	case "persistentvolumeclaim", "persistentvolumeclaims", "pvc":
		return client.PvcGVR, true
	case "persistentvolume", "persistentvolumes", "pv":
		return client.PvGVR, true
	case "storageclass", "storageclasses", "sc":
		return client.ScGVR, true
	case "networkpolicy", "networkpolicies", "netpol", "np":
		return client.NpGVR, true
	case "poddisruptionbudget", "poddisruptionbudgets", "pdb":
		return client.PdbGVR, true
	case "event", "events", "ev":
		return client.EvGVR, true
	case "endpoint", "endpoints", "ep":
		return client.EpGVR, true
	case "endpointslice", "endpointslices", "eps":
		return client.EpsGVR, true
	case "clusterrole", "clusterroles", "cr":
		return client.CrGVR, true
	case "clusterrolebinding", "clusterrolebindings", "crb":
		return client.CrbGVR, true
	case "role", "roles", "ro":
		return client.RoGVR, true
	case "rolebinding", "rolebindings", "rb":
		return client.RobGVR, true
	case "crd", "crds", "customresourcedefinition", "customresourcedefinitions":
		return client.CrdGVR, true
	}
	if a != nil && a.command != nil && a.command.alias != nil {
		if gvr, ok := a.command.alias.Resolve(cmd.NewInterpreter(k)); ok {
			return gvr, true
		}
	}

	return nil, false
}

func isClusterScopedNavGVR(gvr *client.GVR) bool {
	switch gvr {
	case client.NodeGVR, client.NsGVR, client.PvGVR, client.ScGVR,
		client.CrGVR, client.CrbGVR, client.CrdGVR, client.PcGVR:
		return true
	default:
		return false
	}
}

func (a *App) applyNavNamespace(ns string) error {
	ns = normalizeNavNamespace(ns)
	if err := a.switchNS(ns); err != nil {
		return err
	}
	if rv, ok := a.Content.Top().(ResourceViewer); ok {
		rv.SwitchNamespace(ns)
	}

	return nil
}

func topTable(c model.Component) *Table {
	if c == nil {
		return nil
	}
	if tv, ok := c.(interface{ GetTable() *Table }); ok {
		return tv.GetTable()
	}

	return nil
}

// rowRefOf names the row of a table path. A row of the current context's
// cluster has no cluster in its path. A row that stands for several clusters is
// the current context's no more than any other's: it lists the clusters that have the object.
func (a *App) rowRefOf(tbl *Table, path string) agent.RowRef {
	if client.IsGroupFQN(path) {
		ns, name := client.Namespaced(path)
		clusters := groupClusters(tbl, path)
		if clusters == nil {
			clusters = []string{}
		}

		return agent.RowRef{Namespace: ns, Name: name, Clusters: clusters}
	}
	cluster, rest := client.SplitClusterFQN(path)
	if cluster == "" {
		cluster = a.currentName()
	}
	ns, name := client.Namespaced(rest)

	return agent.RowRef{Cluster: cluster, Namespace: ns, Name: name}
}

// ------------------------------------------------------------------ approval

// panelApprover asks the user, in a dialog, to approve what the agent wants to change.
type panelApprover struct{ a *App }

// Approve implements agent.Approver.
func (p panelApprover) Approve(ctx context.Context, ap *agent.Approval) (agent.Decision, error) {
	a := p.a
	answer := make(chan agent.Decision, 1)
	a.agentOnUI(func() { a.askApproval(ctx, ap, answer) })

	select {
	case d := <-answer:
		return d, nil
	case <-ctx.Done():
		a.agentOnUI(a.dropApproval)

		return agent.Deny, ctx.Err()
	}
}

// askApproval shows the dialog. It runs on the UI goroutine.
func (a *App) askApproval(ctx context.Context, ap *agent.Approval, answer chan<- agent.Decision) {
	a.askApprovalForSession(ctx, nil, ap, answer)
}

// askApprovalForSession binds an approval to the owning session/panel when
// sess is non-nil. Background tabs and closed-drawer reattach approvals attach
// to sess.Panel (lighting up tabStateNeedsYou) without popping a global modal
// over startup or another active tab.
func (a *App) askApprovalForSession(ctx context.Context, sess *agentSession, ap *agent.Approval, answer chan<- agent.Decision) {
	if ctx.Err() != nil {
		return
	}
	before := a.GetFocus()
	a.slimHeader().Pulse(ui.PulseAttention)
	label := a.approvalClusters(ap)

	if sess != nil {
		if sess.Panel != nil {
			sess.Panel.setPendingApproval(ap, label, answer)
		}
		drawerOpen := a.agentBody != nil && a.agentBody.shown
		isActive := drawerOpen && a.activeSessionID == sess.ID
		if !isActive {
			return
		}
		if ap.Detail == "" && a.agentFocused() {
			return
		}
	} else {
		if a.agentBody != nil && !a.agentBody.shown {
			a.agentBody.shown = true
			a.agentFlash(model.FlashWarn, "agent awaits your approval: "+ui.PlainText(ap.Action.Verb)+" on "+label)
			if a.agentBody.takeover() && a.agentPanel != nil {
				before = a.agentPanel
			}
		}
		if ap.Detail == "" && a.agentFocused() && a.agentPanel != nil {
			a.agentPanel.setPendingApproval(ap, label, answer)
			return
		}
	}

	a.showApproval(sess, ap, label, answer, before)
}

// reviewApproval shows the dialog of the approval that waits in the active tab.
func (a *App) reviewApproval() {
	sess := a.activeAgentSession()
	if sess == nil || sess.Panel == nil || sess.Panel.pendingApproval == nil {
		return
	}
	pa := sess.Panel.pendingApproval
	a.showApproval(sess, pa.ap, pa.clusterLabel, pa.answer, a.GetFocus())
}

// showApproval shows the dialog of an approval, whole. before gets the focus
// once it is answered.
func (a *App) showApproval(sess *agentSession, ap *agent.Approval, label string, answer chan<- agent.Decision, before tview.Primitive) {
	st := a.Styles
	d := st.Dialog()
	fr := st.Frame().Status
	spec := &dialog.ApprovalSpec{
		Title:        "Approve " + ap.Action.Verb,
		Verb:         ap.Action.Verb,
		Object:       ap.Action.Object,
		Cluster:      label,
		ClusterColor: a.clusterColor(ap.Action.Cluster),
		Summary:      ap.Summary,
		Reason:       approvalReason(ap),
		Detail:       ap.Detail,
		Danger:       !ap.CanTrust,
		AddColor:     fr.NewColor.Color(),
		DelColor:     fr.ErrorColor.Color(),
		DimColor:     d.FgColor.Color(),
	}
	if ap.CanTrust {
		spec.TrustLabel = "Approve all on " + a.clusterLabel(ap.Action.Cluster) + " this session"
	}
	if sess != nil {
		a.approvalModalSessionID = sess.ID
	} else {
		a.approvalModalSessionID = ""
	}
	dlg := dialog.ShowApproval(&d, a.Main, spec, func(c dialog.ApprovalChoice) {
		if sess != nil {
			if a.approvalModalSessionID == sess.ID {
				a.approvalModalSessionID = ""
			}
			if sess.Panel != nil {
				sess.Panel.clearPendingApproval()
			}
		}
		select {
		case answer <- map[dialog.ApprovalChoice]agent.Decision{
			dialog.ApprovalDeny:    agent.Deny,
			dialog.ApprovalApprove: agent.ApproveOnce,
			dialog.ApprovalTrust:   agent.ApproveContext,
		}[c]:
		default:
		}
		a.restoreFocus(before)
	})
	a.SetFocus(dlg)
}

// approvalClusters names the clusters that an approval is about.
func (a *App) approvalClusters(ap *agent.Approval) string {
	cc := ap.Action.Clusters
	if ap.Action.Cluster != "" {
		cc = []string{ap.Action.Cluster}
	}
	names := make([]string, 0, len(cc))
	for _, c := range cc {
		label := a.clusterLabel(c)
		if label != c {
			label += " (" + c + ")"
		}
		names = append(names, label)
	}

	return strings.Join(names, ", ")
}

// approvalReason says why the gatekeeper did not let a change through. The
// words are a model's: they are named as such.
func approvalReason(ap *agent.Approval) string {
	if ap.Reason == "" {
		return ""
	}

	return "gatekeeper: " + ap.Reason
}

// dropApproval removes the dialog or inline banner of an approval that is not wanted any more.
func (a *App) dropApproval() {
	if a.agentPanel != nil {
		a.agentPanel.clearPendingApproval()
	}
	a.approvalModalSessionID = ""
	dialog.DismissApproval(a.Main)
	a.restoreFocus(nil)
}

// dropApprovalForSession clears only the owning session's inline approval and,
// if that session currently owns the global modal dialog, dismisses it.
func (a *App) dropApprovalForSession(sess *agentSession) {
	if sess == nil {
		a.dropApproval()
		return
	}
	if sess.Panel != nil {
		sess.Panel.clearPendingApproval()
	}
	if a.approvalModalSessionID == sess.ID {
		a.approvalModalSessionID = ""
		dialog.DismissApproval(a.Main)
		a.restoreFocus(nil)
	}
}

// restoreFocus gives the focus back to what had it before a dialog took it.
func (a *App) restoreFocus(p tview.Primitive) {
	if p != nil {
		a.SetFocus(p)

		return
	}
	a.focusViews()
}

// ------------------------------------------------------------ zero config

// findAgent looks for credentials, off the UI goroutine, then picks one: the
// candidate want names, the only one there is, or one the user chooses. An
// empty want takes the only one without asking; "?" always asks.
func (a *App) findAgent(want string) {
	if want != "" || !a.agentFinding {
		a.agentPick++ // a switch still under way is not wanted any more
		a.agentWant, a.agentFindPick = want, a.agentPick
	}
	if a.agentFinding {
		return
	}
	a.agentFinding = true
	a.agentNotice("", "", "Looking for model credentials…")
	find := a.agentFind
	if find == nil {
		find = func(ctx context.Context) []discover.Candidate { return discover.Find(ctx, discover.System()) }
	}
	go func() {
		cc := find(context.Background())
		a.agentOnUI(func() {
			a.agentFinding = false
			if a.agentFindPick != a.agentPick {
				return
			}
			a.agentFound(cc, a.agentWant)
		})
	}()
}

// agentFound acts on what findAgent found. It runs on the UI goroutine.
func (a *App) agentFound(cc []discover.Candidate, want string) {
	if len(cc) == 0 {
		a.agentProblem(agentNoCredentials, agentHowToSetUp)

		return
	}
	if want != "" && want != "?" {
		for i := range cc {
			if cc[i].ID == want {
				a.agentUse(&cc[i], true)

				return
			}
		}
		ids := make([]string, 0, len(cc))
		for i := range cc {
			ids = append(ids, cc[i].ID)
		}
		msg := fmt.Sprintf("No credentials for %s. Found: %s.", want, strings.Join(ids, ", "))
		a.agentFlash(model.FlashErr, "agent: "+msg)
		a.agentNotice(msg, "Pick one with :agent use.", "")

		return
	}
	if len(cc) == 1 && want == "" {
		a.agentUse(&cc[0], false)

		return
	}
	if a.questionOpen() {
		a.agentFlash(model.FlashInfo, "agent: answer the open question first, then type :agent use again")

		return
	}
	titles := make([]string, 0, len(cc))
	for i := range cc {
		titles = append(titles, cc[i].Title())
	}
	a.agentNotice("", "", "Pick a model.")
	before := a.GetFocus()
	d := a.Styles.Dialog()
	dialog.ShowSelection(&d, a.Main, "Agent model", titles, func(i int) {
		a.restoreFocus(before)
		if i < 0 || i >= len(cc) {
			a.agentNotice("No model picked.", "Pick one with :agent use.", "")

			return
		}
		a.agentUse(&cc[i], true)
	})
	if dlg := a.Main.GetPrimitive(dialogPage); dlg != nil {
		a.SetFocus(dlg)
	}
}

// agentUse makes a candidate the model of the session: it picks the model if
// need be, off the UI goroutine, then starts a new conversation with it. With
// retry, a lookup that failed a moment ago is tried again.
func (a *App) agentUse(c *discover.Candidate, retry bool) {
	a.agentNotice("", "", "Starting "+c.Label+"…")
	resolve := a.agentResolve
	if resolve == nil {
		resolve = a.catalog().Pick
	}
	cand := *c
	a.agentPick++
	pick := a.agentPick
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), agentResolveTimeout)
		defer cancel()
		ch, err := resolve(ctx, &cand, retry)
		a.agentOnUI(func() {
			if pick != a.agentPick {
				return
			}
			if err != nil {
				a.agentProblem(err.Error(), "Choose one with :agent model, or pick another with :agent use.")
				cfg := cand.Config
				a.agentFailed = &cfg
				return
			}
			cand.Config.Model = ch.Model
			a.agentStart(&cand.Config, cand.Label, ch.Refused...)
		})
	}()
}

// activeAgentSession returns the active session, or nil if none is active.
func (a *App) activeAgentSession() *agentSession {
	for _, s := range a.agentSessions {
		if s.ID == a.activeSessionID {
			return s
		}
	}

	return nil
}

// agentModel switches the model of the active session and sets the default for
// new sessions.
func (a *App) agentModel(id string) {
	var (
		cfg *config.Agent
		err error
	)
	if sess := a.activeAgentSession(); sess != nil && sess.Config != nil {
		c := *sess.Config
		cfg = &c
	} else {
		cfg, err = a.agentConfig()
	}
	if cfg == nil && a.agentFailed != nil {
		c := *a.agentFailed
		cfg, err = &c, nil
	}
	if err != nil || cfg == nil {
		a.agentFlash(model.FlashErr, "agent: no provider yet: pick one with :agent use")

		return
	}
	cfg.Model = id
	a.agentStart(cfg, id)
}

// agentStart validates a configuration and switches the active session to it
// in place, or opens a conversation if the active session has none.
// Other sessions and watches carry on untouched, and the chosen model becomes
// the default for new sessions.
// refused are the models that would have been used if there was access to them.
func (a *App) agentStart(cfg *config.Agent, label string, refused ...string) {
	a.agentPick++
	c := a.withOwnSettings(cfg)
	if err := c.Validate(); err != nil {
		a.agentProblem(err.Error(), "Pick another model with :agent use.")

		return
	}
	msg := "agent: " + label + " · " + c.Model
	if len(refused) > 0 {
		msg += " (no access to " + strings.Join(refused, ", ") + ")"
	}
	if sess := a.activeAgentSession(); sess != nil && sess.Conv != nil {
		if err := sess.Conv.SetModel(agent.ModelOptions{Config: c, LightModel: a.agentLightModel(c)}); err != nil {
			a.agentProblem(err.Error(), "Pick another model with :agent use.")

			return
		}
		a.agentCfg, a.agentFailed = c, nil
		sess.Config = c
		if sess.Conv.Busy() {
			msg += " (after this reply)"
		}
		a.agentFlash(model.FlashInfo, msg)

		return
	}
	prevCfg := a.agentCfg
	a.agentCfg, a.agentFailed = c, nil
	if sess := a.activeAgentSession(); sess != nil && sess.Conv == nil {
		_ = a.closeAgentSession(sess.ID)
	}
	a.showAgent(true)
	if a.agentPanel == nil || a.agentPanel.Conversation() == nil {
		if prevCfg != nil {
			a.agentCfg = prevCfg
		}

		return
	}
	a.agentFlash(model.FlashInfo, msg)
}

// agentProblem says why a model cannot be used: in the panel, or in a flash
// when a conversation goes on there, or no panel is open.
func (a *App) agentProblem(problem, fix string) {
	a.agentNotice(problem, fix, "")
	if p := a.agentPanel; p == nil || p.Conversation() != nil {
		a.agentFlash(model.FlashErr, "agent: "+problem)
	}
}

// agentNotice changes what a panel without a conversation says.
func (a *App) agentNotice(problem, fix, status string) {
	if p := a.agentPanel; p != nil && p.Conversation() == nil {
		p.notice(problem, fix, status)
	}
}

// ------------------------------------------------------------------- tabs

// agentTabs returns the view models for the persistent right-edge tab rail.
func (a *App) agentTabs() []agentTab {
	if len(a.agentSessions) == 0 {
		return []agentTab{{Index: 1, State: tabStateIdle}}
	}
	out := make([]agentTab, 0, len(a.agentSessions))
	for i, s := range a.agentSessions {
		state := tabStateIdle
		spin := 0
		busy := false
		if s.Panel != nil {
			spin = s.Panel.spin
			busy = s.Panel.Busy()
			switch {
			case s.Panel.pendingApproval != nil:
				state = tabStateNeedsYou
			case busy:
				state = tabStateWorking
			case s.Panel.hasError:
				state = tabStateError
			case s.Unread:
				state = tabStateUnread
			}
		} else if s.Unread {
			state = tabStateUnread
		}
		out = append(out, agentTab{
			Index:   i + 1,
			ID:      s.ID,
			Summary: s.Summary,
			State:   state,
			Active:  s.ID == a.activeSessionID,
			Spin:    spin,
			Busy:    busy,
		})
	}

	return out
}

func (a *App) agentSessionTabInfo(sess *agentSession) (index int, summary string) {
	for i, s := range a.agentSessions {
		if s == sess {
			return i + 1, s.Summary
		}
	}

	return 0, sess.Summary
}

func (a *App) clickAgentTab(index int) {
	if a.agentBody != nil && a.agentBody.shown {
		if index >= 1 && index <= len(a.agentSessions) && a.agentSessions[index-1].ID == a.activeSessionID {
			a.hideAgent()

			return
		}
	}
	a.jumpAgentTab(index)
}

func (a *App) jumpAgentTab(index int) {
	if len(a.agentSessions) == 0 && index == 1 {
		a.showAgent(true)

		return
	}
	if index < 1 || index > len(a.agentSessions) {
		return
	}
	a.switchAgentSession(a.agentSessions[index-1].ID)
}

func (a *App) cycleAgentTab(delta int) {
	if len(a.agentSessions) < 2 {
		return
	}
	cur := 0
	for i, s := range a.agentSessions {
		if s.ID == a.activeSessionID {
			cur = i
			break
		}
	}
	next := (cur + delta + len(a.agentSessions)) % len(a.agentSessions)
	a.switchAgentSession(a.agentSessions[next].ID)
}

func onAgentPrompt(sess *agentSession, prompt string) {
	sess.PromptCount++
	sess.lastPrompt = prompt
	if sess.Summary == "" {
		sess.Summary = truncatePromptSummary(compactUserPrompt(prompt))
	}
}

func (a *App) refineAgentSummary(sess *agentSession, prompt string) {
	if prompt == "" || sess.summaryGen == sess.PromptCount {
		return
	}
	if sess.PromptCount != 1 && (sess.PromptCount <= 5 || sess.PromptCount%5 != 1) {
		return
	}
	sess.summaryGen = sess.PromptCount
	gen := sess.summaryGen
	cfg := sess.Config
	if cfg == nil {
		cfg, _ = a.agentConfig()
	}
	summarize := a.agentSummarize
	if summarize == nil {
		if cfg == nil {
			return
		}
		lightFn := a.agentLightModel(cfg)
		summarize = func(ctx context.Context, c *config.Agent, p string) (string, error) {
			return summarizeWithLightModel(ctx, c, lightFn, p)
		}
	}
	sessID := sess.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), summaryTimeout)
		defer cancel()
		summary, err := summarize(ctx, cfg, prompt)
		if err != nil || summary == "" {
			return
		}
		summary = cleanSummary(summary)
		if summary == "" {
			return
		}
		a.agentOnUI(func() {
			for _, s := range a.agentSessions {
				if s.ID == sessID && s.summaryGen == gen {
					s.Summary = summary
					break
				}
			}
		})
	}()
}

func (a *App) onAgentTurnEnd(sess *agentSession, stop agent.StopReason) {
	if stop == agent.StopCanceled {
		return
	}
	drawerOpen := a.agentBody != nil && a.agentBody.shown
	if drawerOpen && a.activeSessionID == sess.ID {
		sess.Unread = false
		if rc, ok := sess.Conv.(*remoteConversation); ok {
			sess.viewedTurnSeq = rc.seenSeq()
		}
		a.markRemoteSessionRead(sess)
	} else {
		sess.Unread = true
		sess.viewedTurnSeq = 0
	}
	if stop != agent.StopError {
		a.refineAgentSummary(sess, sess.lastPrompt)
	}
}

func (a *App) closeActiveAgentTab() {
	sess := a.activeAgentSession()
	if sess == nil {
		return
	}
	a.confirmCloseAgentSession(sess.ID, nil)
}

func (a *App) confirmCloseAgentSession(id string, onClosed func()) {
	var target *agentSession
	for _, s := range a.agentSessions {
		if s.ID == id {
			target = s
			break
		}
	}
	if target == nil {
		return
	}
	doClose := func() {
		if err := a.closeAgentSession(id); err != nil {
			a.agentFlash(model.FlashErr, err.Error())
			return
		}
		if a.agentPanel != nil && a.agentBody != nil && a.agentBody.shown {
			a.focusAgent()
		} else {
			a.focusViews()
		}
		if onClosed != nil {
			onClosed()
		}
	}
	if target.Panel == nil || !target.Panel.Busy() {
		doClose()
		return
	}
	before := a.GetFocus()
	confirmed := false
	d := a.Styles.Dialog()
	dialog.ShowConfirm(&d, a.Main, "Close Agent Tab", "An agent turn is still running. Close this tab?", func() {
		confirmed = true
		doClose()
	}, func() {
		if !confirmed {
			a.restoreFocus(before)
		}
	})
	if dlg := a.Main.GetPrimitive(dialogPage); dlg != nil {
		a.SetFocus(dlg)
	}
}

// anyAgentBusy reports whether any concurrent agent session is currently running a turn.
func (a *App) anyAgentBusy() bool {
	for _, s := range a.agentSessions {
		if s.Panel != nil && s.Panel.Busy() {
			return true
		}
	}

	return false
}

// requestQuit exits Scry immediately if no agent turn is running, or prompts
// for confirmation when an agent turn is in progress.
func (a *App) requestQuit() {
	if !a.anyAgentBusy() {
		a.BailOut(0)

		return
	}
	if a.quitConfirming {
		return
	}
	a.quitConfirming = true
	before := a.GetFocus()
	d := a.Styles.Dialog()
	msg := "An agent turn is still running. Quit Scry?"
	if rc, _, _ := a.remoteAttachment(); rc != nil {
		msg = "An agent turn is still running on the daemon. Detach and quit Scry? (The turn will keep running.)"
	}
	dialog.ShowConfirm(&d, a.Main, "Quit Scry", msg, func() {
		a.quitConfirming = false
		a.BailOut(0)
	}, func() {
		a.quitConfirming = false
		a.restoreFocus(before)
	})
	if dlg := a.Main.GetPrimitive(dialogPage); dlg != nil {
		a.SetFocus(dlg)
	}
}
