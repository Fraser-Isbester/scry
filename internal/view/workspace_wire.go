// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/dao"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/model"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/view/cmd"
	"github.com/fraser-isbester/scry/internal/workspace"
)

const (
	defaultWorkspaceID         = "default"
	remoteFleetSyncTimeout     = 5 * time.Second
	remoteStreamInitialBackoff = 250 * time.Millisecond
	remoteStreamMaxBackoff     = 5 * time.Second
)

// workspaceState holds the App's local Workspace FSM store and optional remote
// gRPC workspace attachment.
type workspaceState struct {
	wsMu             sync.RWMutex
	wsStore          *workspace.Store
	remoteClient     *remote.Client
	remoteNav        *remote.WorkspaceNavigator
	remoteWSID       string
	remoteCtx        context.Context
	remoteCancel     context.CancelFunc
	remoteCmdCh      chan workspace.Command
	remoteWatchCnt   atomic.Int32
	pendingLocalCmds int
	localAckedRev    uint64
	lastProjected    workspace.State
	lastProjectedRev uint64
	hasProjected     bool
	projecting       bool
}

func (a *App) remoteAttachment() (*remote.Client, string, context.Context) {
	a.wsMu.RLock()
	defer a.wsMu.RUnlock()

	return a.remoteClient, a.remoteWSID, a.remoteCtx
}

// WorkspaceStore returns the App's local *workspace.Store, initializing it
// lazily from the current TUI state and config if needed.
func (a *App) WorkspaceStore() *workspace.Store {
	a.wsMu.RLock()
	st := a.wsStore
	a.wsMu.RUnlock()
	if st != nil {
		return st
	}

	a.wsMu.Lock()
	defer a.wsMu.Unlock()
	if a.wsStore == nil {
		a.wsStore = workspace.NewStore(a.initialWorkspaceState(), a.workspaceEnv)
	}

	return a.wsStore
}

// WorkspaceCapabilities returns the exact legal CapabilitySet for the active
// workspace state (from the attached remote server if connected, otherwise from
// the local WorkspaceStore).
func (a *App) WorkspaceCapabilities() workspace.CapabilitySet {
	a.wsMu.RLock()
	rnav := a.remoteNav
	a.wsMu.RUnlock()
	if rnav != nil {
		if last := rnav.LastState(); last != nil {
			if pbCaps := last.GetCapabilities(); pbCaps != nil {
				return remote.CapabilitySetFromProto(pbCaps)
			}
			return workspace.Capabilities(remote.WorkspaceStateFromProto(last), a.workspaceEnv())
		}
	}

	return a.WorkspaceStore().Capabilities()
}

// AttachRemote attaches the TUI to a scry core server workspace over gRPC and
// starts WatchWorkspace and WatchSessions projection goroutines. The returned
// stop function cancels the streams, waits for the watcher goroutines to exit,
// and detaches the remote client without closing daemon-hosted agent sessions.
func (a *App) AttachRemote(c *remote.Client, workspaceID string) func() {
	if c == nil {
		return func() {}
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = defaultWorkspaceID
	}

	rnav := remote.NewWorkspaceNavigator(c.Workspace(), wsID)
	ctx, cancel := context.WithCancel(context.Background())
	cmdCh := make(chan workspace.Command, 64)

	a.wsMu.Lock()
	if a.remoteCancel != nil {
		a.remoteCancel()
	}
	a.remoteClient = c
	a.remoteNav = rnav
	a.remoteWSID = wsID
	a.remoteCtx = ctx
	a.remoteCancel = cancel
	a.remoteCmdCh = cmdCh
	a.wsMu.Unlock()

	// Sync the TUI's active fleet selection to scry serve immediately so the
	// daemon's Fleet matches the TUI's clusters before any agent turn runs.
	a.syncRemoteFleet()
	a.refreshRemoteWatchCountAsync()

	cmdDone := make(chan struct{})
	go func() {
		defer close(cmdDone)
		a.drainRemoteWorkspaceCmds(ctx, c, rnav, wsID, cmdCh)
	}()

	wsDone := make(chan struct{})
	go func() {
		defer close(wsDone)
		a.watchRemoteWorkspace(ctx, c, rnav, wsID)
	}()

	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		a.syncRemoteAgentSessions(ctx, c, wsID)
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-wsDone
			<-agentDone
			<-cmdDone
			a.wsMu.Lock()
			if a.remoteNav == rnav {
				a.remoteClient = nil
				a.remoteNav = nil
				a.remoteWSID = ""
				a.remoteCtx = nil
				a.remoteCancel = nil
				a.remoteCmdCh = nil
			}
			a.wsMu.Unlock()
		})
	}
}

func (a *App) watchRemoteWorkspace(ctx context.Context, c *remote.Client, rnav *remote.WorkspaceNavigator, workspaceID string) {
	ws := c.Workspace()
	if ws == nil {
		return
	}
	var lastRev uint64
	backoff := remoteStreamInitialBackoff

	for {
		if ctx.Err() != nil {
			return
		}
		stream, err := ws.WatchWorkspace(ctx, &scryv1.WatchWorkspaceRequest{
			WorkspaceId:   workspaceID,
			SinceRevision: lastRev,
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
			pb := ev.GetState()
			if pb == nil {
				continue
			}
			backoff = remoteStreamInitialBackoff
			if rev := pb.GetRevision(); rev > lastRev {
				lastRev = rev
			}
			rnav.UpdateState(pb)
			a.applyWorkspaceState(remote.WorkspaceStateFromProto(pb))
		}

		if !sleepBackoff(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff)
	}
}

func (a *App) drainRemoteWorkspaceCmds(
	ctx context.Context,
	c *remote.Client,
	rnav *remote.WorkspaceNavigator,
	workspaceID string,
	ch <-chan workspace.Command,
) {
	ws := c.Workspace()
	if ws == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case wsCmd := <-ch:
			if wsCmd == nil {
				a.wsMu.Lock()
				if a.pendingLocalCmds > 0 {
					a.pendingLocalCmds--
				}
				a.wsMu.Unlock()
				continue
			}
			pbCmd, err := remote.CommandToProto(wsCmd)
			if err != nil {
				a.wsMu.Lock()
				if a.pendingLocalCmds > 0 {
					a.pendingLocalCmds--
				}
				a.wsMu.Unlock()
				continue
			}
			callCtx, cancel := context.WithTimeout(ctx, remoteFleetSyncTimeout)
			resp, err := ws.Dispatch(callCtx, &scryv1.DispatchRequest{
				WorkspaceId: workspaceID,
				Command:     pbCmd,
			})
			cancel()
			var ackState *workspace.State
			a.wsMu.Lock()
			if err == nil && resp != nil && resp.GetState() != nil {
				rnav.UpdateState(resp.GetState())
				if rev := resp.GetState().GetRevision(); rev > a.localAckedRev {
					a.localAckedRev = rev
				}
				st := remote.WorkspaceStateFromProto(resp.GetState())
				ackState = &st
			}
			if a.pendingLocalCmds > 0 {
				a.pendingLocalCmds--
			}
			a.wsMu.Unlock()
			if ackState != nil {
				snap := ackState.Clone()
				a.agentOnUI(func() {
					if snap.Revision >= a.lastProjectedRev {
						a.lastProjected = snap
						a.lastProjectedRev = snap.Revision
						a.hasProjected = true
					}
				})
			}
		}
	}
}

// currentFleetSelection builds the domain workspace.FleetSelection from App.Config.
func (a *App) currentFleetSelection() workspace.FleetSelection {
	if a.Config == nil {
		return workspace.FleetSelection{}
	}
	fs := a.Config.FleetSelection()
	if len(fs.Contexts) > 0 {
		primary := a.Config.Scry.ActiveContextName()
		if primary == "" || !slices.Contains(fs.Contexts, primary) {
			primary = fs.Contexts[0]
		}
		return workspace.FleetSelection{
			Contexts: slices.Clone(fs.Contexts),
			Primary:  primary,
		}
	}
	if ctxName := a.Config.Scry.ActiveContextName(); ctxName != "" {
		return workspace.FleetSelection{
			Contexts: []string{ctxName},
			Primary:  ctxName,
		}
	}
	return workspace.FleetSelection{}
}

// syncRemoteFleet pushes the TUI's active fleet selection to scry serve via
// WorkspaceService.Dispatch(SetFleet), which reconciles the server's Fleet and
// Workspace in strict FIFO order with subsequent view commands.
func (a *App) syncRemoteFleet() {
	rc, _, _ := a.remoteAttachment()
	if rc == nil {
		return
	}
	sel := a.currentFleetSelection()
	if len(sel.Contexts) == 0 {
		return
	}
	a.syncWorkspaceCmd(workspace.SetFleet{Fleet: sel})
}

// syncWorkspaceCmd forwards a manual TUI workspace transition to the attached
// remote WorkspaceService (or local wsStore) while suppressing echoes from
// projectWorkspaceState.
func (a *App) syncWorkspaceCmd(wsCmd workspace.Command) {
	if wsCmd == nil || a.projecting {
		return
	}
	a.wsMu.Lock()
	cmdCh := a.remoteCmdCh
	st := a.wsStore
	if cmdCh != nil {
		select {
		case cmdCh <- wsCmd:
			a.pendingLocalCmds++
		default:
		}
		a.wsMu.Unlock()
		return
	}
	a.wsMu.Unlock()
	if st != nil {
		_, _, _ = st.Dispatch(wsCmd)
	}
}

func (a *App) syncWorkspacePush(c model.Component) {
	if c == nil || a.projecting {
		return
	}
	ns := client.NamespaceAll
	if a.Config != nil {
		ns = workspace.NormalizeNamespace(a.Config.ActiveNamespace())
	}
	vs := a.componentToViewState(c, ns)
	a.syncWorkspaceCmd(workspace.PushView{View: vs})
}

func (a *App) syncWorkspacePop() {
	if a.projecting {
		return
	}
	a.syncWorkspaceCmd(workspace.PopView{})
}

func sleepBackoff(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > remoteStreamMaxBackoff {
		return remoteStreamMaxBackoff
	}
	return d
}

// workspaceContext formats the live workspace ViewState and its exact legal
// Capabilities for inclusion in the agent's <scry> prompt block.
func (a *App) workspaceContext(ctx context.Context) string {
	a.wsMu.RLock()
	rnav := a.remoteNav
	a.wsMu.RUnlock()
	if rnav != nil {
		if ws := rnav.WorkspaceContext(ctx); ws != "" {
			return ws
		}
	}

	return remote.NewStoreNavigator(a.WorkspaceStore()).WorkspaceContext(ctx)
}

func (a *App) initialWorkspaceState() workspace.State {
	st := workspace.State{
		WorkspaceID: defaultWorkspaceID,
	}
	if a.Config != nil {
		fs := a.Config.FleetSelection()
		if len(fs.Contexts) > 0 {
			primary := a.Config.Scry.ActiveContextName()
			if primary == "" || !slices.Contains(fs.Contexts, primary) {
				primary = fs.Contexts[0]
			}
			st.Fleet = workspace.FleetSelection{
				Contexts: slices.Clone(fs.Contexts),
				Primary:  primary,
			}
		} else if ctxName := a.Config.Scry.ActiveContextName(); ctxName != "" {
			st.Fleet = workspace.FleetSelection{
				Contexts: []string{ctxName},
				Primary:  ctxName,
			}
		}
	}

	ns := client.NamespaceAll
	if a.Config != nil {
		ns = workspace.NormalizeNamespace(a.Config.ActiveNamespace())
	}

	if a.Content != nil {
		if comps := a.Content.Peek(); len(comps) > 0 {
			st.Stack = make([]workspace.ViewState, 0, len(comps))
			for _, c := range comps {
				st.Stack = append(st.Stack, a.componentToViewState(c, ns))
			}
		}
	}
	if len(st.Stack) == 0 {
		st.Stack = []workspace.ViewState{
			workspace.TableView{
				GVR:       *client.PodGVR,
				Namespace: ns,
			},
		}
	}

	return st
}

func (a *App) componentToViewState(c model.Component, activeNS string) workspace.ViewState {
	switch v := c.(type) {
	case *Log:
		var (
			path string
			gvr  client.GVR
		)
		if v.model != nil {
			path = v.model.GetPath()
			if g := v.model.GVR(); g != nil {
				gvr = *g
			}
		}
		return workspace.LogView{
			Ref:    client.ParseResourceRef(path),
			GVR:    gvr,
			Follow: true,
		}
	case *LiveView:
		kind := workspace.DetailDescribe
		if strings.EqualFold(v.Name(), yamlAction) {
			kind = workspace.DetailYAML
		}
		var (
			path string
			gvr  client.GVR
		)
		if v.model != nil {
			path = v.model.GetPath()
			if g := v.model.GVR(); g != nil {
				gvr = *g
			}
		}
		return workspace.DetailView{
			Kind: kind,
			Ref:  client.ParseResourceRef(path),
			GVR:  gvr,
		}
	case *Flow:
		ns := activeNS
		if v.svc.Namespace != "" {
			ns = v.svc.Namespace
		}
		return workspace.FlowView{Namespace: ns}
	case *GPU:
		return workspace.GPUView{}
	case *Drift:
		return workspace.DriftView{Namespace: activeNS}
	default:
		gvr := *client.PodGVR
		if gv, ok := c.(interface{ GVR() *client.GVR }); ok && gv.GVR() != nil && gv.GVR().String() != "" {
			gvr = *gv.GVR()
		} else if c != nil {
			if resolved, ok := a.resolveNavGVR(c.Name()); ok && resolved != nil {
				gvr = *resolved
			}
		}
		tv := workspace.TableView{
			GVR:       gvr,
			Namespace: activeNS,
			Grouped:   a.grouping(),
		}
		if tbl := topTable(c); tbl != nil {
			tv.FaultsOnly = tbl.Toast()
			tv.Wide = tbl.Wide()
			if flt := strings.TrimSpace(tbl.CmdBuff().GetText()); flt != "" {
				tv.Filter = flt
			}
			sc := tbl.SortCol()
			if sc.Name != "" {
				tv.SortCol = sc.Name
				tv.SortAsc = sc.ASC
			}
		}
		return tv
	}
}

func (a *App) workspaceEnv() workspace.Env {
	env := workspace.Env{}
	if a.Config != nil {
		fs := a.Config.FleetSelection()
		if len(fs.Contexts) > 0 {
			ro := make(map[string]bool, len(fs.Contexts))
			for _, c := range fs.Contexts {
				if a.Config.IsReadOnlyFor(c) {
					ro[c] = true
				}
			}
			if len(ro) > 0 {
				env.ReadOnlyContexts = ro
			}
		} else if ctxName := a.Config.Scry.ActiveContextName(); ctxName != "" && a.Config.IsReadOnlyFor(ctxName) {
			env.ReadOnlyContexts = map[string]bool{ctxName: true}
		}
	}
	if a.fleet != nil {
		sessions := a.fleet.Sessions()
		if len(sessions) > 0 {
			reach := make(map[string]bool, len(sessions))
			for _, s := range sessions {
				reach[string(s.Name())] = s.Health() != fleet.Offline
			}
			env.ReachableContexts = reach
		}
	}

	return env
}

// applyWorkspaceState projects a Workspace FSM state onto the main TUI viewport
// on the UI goroutine while preserving agent panel focus.
//
//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) applyWorkspaceState(st workspace.State) {
	snap := st.Clone()
	a.agentOnUI(func() {
		wasFocused := a.agentFocused()
		defer func() {
			if wasFocused {
				a.focusAgent()
			}
		}()
		_ = a.projectWorkspaceState(snap, nil)
	})
}

// applyWorkspaceStateSync projects st on the UI goroutine, waits for completion
// or ctx cancellation, and returns any projection error.
//
//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) applyWorkspaceStateSync(ctx context.Context, st workspace.State, hint *agent.NavTarget) error {
	snap := st.Clone()
	done := make(chan error, 1)
	a.agentOnUI(func() {
		wasFocused := a.agentFocused()
		defer func() {
			if wasFocused {
				a.focusAgent()
			}
		}()
		done <- a.projectWorkspaceState(snap, hint)
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// projectWorkspaceState updates the TUI viewport to reflect st. Must run on the
// UI goroutine.
//
//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) projectWorkspaceState(st workspace.State, hint *agent.NavTarget) error {
	if hint == nil {
		a.wsMu.RLock()
		pending := a.pendingLocalCmds
		acked := a.localAckedRev
		a.wsMu.RUnlock()
		if pending > 0 || (acked > 0 && st.Revision <= acked) {
			return nil
		}
	}

	prev := a.lastProjected
	hasPrev := a.hasProjected

	// Ignore stale or already-projected revisions. The first snapshot of a fresh
	// server workspace is of revision 0 and can come late, so from the server
	// (no hint) 0 is as stale as any other.
	if hasPrev && (hint == nil || st.Revision > 0) && st.Revision <= a.lastProjectedRev {
		return nil
	}

	// On the very first WatchWorkspace snapshot (when the server workspace is
	// still at its fresh default revision <= 1), never overwrite a TUI startup
	// view that is already mounted (e.g. from -n or defaultView). Instead, seed
	// the remote workspace with the TUI's current view.
	if !hasPrev && hint == nil && a.Content != nil && a.Content.Top() != nil && st.Revision <= 1 {
		seed := a.initialWorkspaceState()
		seed.Revision = st.Revision
		a.lastProjected = seed
		a.lastProjectedRev = st.Revision
		a.hasProjected = true
		if top := seed.Top(); top != nil {
			a.syncWorkspaceCmd(workspace.PushView{View: top})
		}
		return nil
	}

	a.projecting = true
	defer func() { a.projecting = false }()

	// Switch fleet/context only when the fleet selection actually changed.
	if hasPrev && len(st.Fleet.Contexts) > 0 &&
		(!slices.Equal(prev.Fleet.Contexts, st.Fleet.Contexts) || prev.Fleet.Primary != st.Fleet.Primary) {
		p := cmd.NewInterpreter("ctx @" + strings.Join(st.Fleet.Contexts, ","))
		if err := a.useContextArg(p); err != nil {
			return err
		}
	}

	// Handle stack pops (Back).
	if hasPrev && len(st.Stack) < len(prev.Stack) {
		a.popViews(len(prev.Stack) - len(st.Stack))
		a.markProjected(&st)
		if tv, ok := st.Top().(workspace.TableView); ok {
			return a.applyTableProjectionOptions(tv, prev, true, hint)
		}
		return nil
	}

	top := st.Top()
	if top == nil {
		a.markProjected(&st)
		return nil
	}

	isPush := a.Content.Top() == nil
	if hasPrev {
		isPush = isPush || !sameViewIdentity(prev.Top(), top)
	} else {
		isPush = isPush || (hint != nil && strings.TrimSpace(hint.View) != "")
	}

	var err error
	switch v := top.(type) {
	case workspace.TableView:
		err = a.projectTableView(v, prev, hasPrev, isPush, hint)
	case workspace.DetailView:
		err = a.projectDetailView(&st, v, isPush, hint)
	case workspace.LogView:
		err = a.projectLogView(&st, v, prev, hasPrev, isPush, hint)
	case workspace.FlowView:
		err = a.projectFlowView(v, isPush)
	case workspace.GPUView:
		err = a.projectGPUView(isPush)
	case workspace.DriftView:
		err = a.projectDriftView(v, isPush)
	default:
		err = fmt.Errorf("unsupported workspace view state %T", top)
	}
	if err != nil {
		return err
	}

	a.markProjected(&st)

	return nil
}

// markProjected remembers st as what the TUI shows.
func (a *App) markProjected(st *workspace.State) {
	a.lastProjected = st.Clone()
	a.lastProjectedRev = st.Revision
	a.hasProjected = true
}

// popViews goes back n views, or as many as there are.
func (a *App) popViews(n int) {
	for range n {
		if a.Content.Empty() {
			return
		}
		a.PrevCmd(nil)
	}
}

func sameViewIdentity(a, b workspace.ViewState) bool {
	if a == nil || b == nil || a.ViewKind() != b.ViewKind() {
		return false
	}
	switch va := a.(type) {
	case workspace.TableView:
		vb := b.(workspace.TableView)
		return va.GVR.String() == vb.GVR.String()
	case workspace.DetailView:
		vb := b.(workspace.DetailView)
		return va.Kind == vb.Kind && va.Ref == vb.Ref && va.GVR.String() == vb.GVR.String()
	case workspace.LogView:
		vb := b.(workspace.LogView)
		return va.Ref == vb.Ref && va.GVR.String() == vb.GVR.String() && va.Container == vb.Container && va.Interleaved == vb.Interleaved
	default:
		return true
	}
}

//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) projectTableView(tv workspace.TableView, prev workspace.State, hasPrev, isPush bool, hint *agent.NavTarget) error {
	if isPush {
		gvr := tv.GVR
		if gvr.String() == "" {
			gvr = *client.PodGVR
		}
		if a.command != nil && a.command.alias != nil {
			var b strings.Builder
			b.WriteString(gvr.String())
			if !isClusterScopedNavGVR(&gvr) {
				b.WriteByte(' ')
				if tv.Namespace == client.NamespaceAll {
					b.WriteString("all")
				} else {
					b.WriteString(tv.Namespace)
				}
			}
			if tv.Filter != "" {
				b.WriteString(" /")
				b.WriteString(strings.TrimPrefix(tv.Filter, "/"))
			}
			if err := a.command.run(cmd.NewInterpreter(b.String()), "", false, true); err != nil {
				return err
			}
		} else {
			if !isClusterScopedNavGVR(&gvr) {
				if err := a.switchNS(tv.Namespace); err != nil {
					return err
				}
			}
			if a.factory != nil {
				_ = dao.MetaFor(a.factory).LoadResources(a.factory)
			}
			rv := a.tableComponentFor(&gvr)
			if rv == nil {
				return fmt.Errorf("no table component for %s", gvr.String())
			}
			if err := a.inject(rv, false); err != nil {
				return err
			}
			if !isClusterScopedNavGVR(&gvr) {
				rv.SwitchNamespace(tv.Namespace)
			}
			if tv.Filter != "" {
				rv.SetFilter(tv.Filter, true)
			}
		}
		if a.Content != nil {
			if tbl := topTable(a.Content.Top()); tbl != nil {
				tbl.SetToast(tv.FaultsOnly)
				if tv.SortCol != "" {
					tbl.SortBy(tv.SortCol, tv.SortAsc)
				}
				tbl.SetWide(tv.Wide)
			}
		}
		if tv.Grouped != a.grouping() || (hint != nil && hint.Grouped != nil) {
			a.setGrouping(tv.Grouped)
			a.refreshViews()
			a.flashGrouping(tv.Grouped)
		}
		return nil
	}

	return a.applyTableProjectionOptions(tv, prev, hasPrev, hint)
}

//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) applyTableProjectionOptions(tv workspace.TableView, prev workspace.State, hasPrev bool, hint *agent.NavTarget) error {
	prevTV, hadPrevTV := prev.Top().(workspace.TableView)
	if !hasPrev {
		hadPrevTV = false
	}

	nsChanged := !hadPrevTV || tv.Namespace != prevTV.Namespace
	if (nsChanged && (hadPrevTV || tv.Namespace != "")) || (hint != nil && strings.TrimSpace(hint.Namespace) != "") {
		if err := a.applyNavNamespace(tv.Namespace); err != nil {
			return err
		}
	}

	filterChanged := (hadPrevTV && tv.Filter != prevTV.Filter) || (!hadPrevTV && tv.Filter != "")
	explicitFilter := hint != nil && (hint.ClearFilter || strings.TrimSpace(hint.Filter) != "")
	if filterChanged || explicitFilter {
		if top := a.Content.Top(); top != nil {
			top.SetFilter(tv.Filter, true)
		}
	}

	if tbl := topTable(a.Content.Top()); tbl != nil {
		var was *workspace.TableView
		if hadPrevTV {
			was = &prevTV
		}
		projectTableOptions(tbl, &tv, was, hint)
	}

	groupedChanged := hadPrevTV && tv.Grouped != prevTV.Grouped
	if groupedChanged || (hint != nil && hint.Grouped != nil) {
		a.setGrouping(tv.Grouped)
		a.refreshViews()
		a.flashGrouping(tv.Grouped)
	}

	return nil
}

// projectTableOptions sets what differs from the table shown before, nil if there
// was none, and what the hint asks for.
func projectTableOptions(tbl *Table, tv, was *workspace.TableView, hint *agent.NavTarget) {
	if was == nil || tv.FaultsOnly != was.FaultsOnly || (hint != nil && hint.FaultsOnly != nil) {
		tbl.SetToast(tv.FaultsOnly)
	}
	if tv.SortCol != "" && (was == nil || tv.SortCol != was.SortCol || tv.SortAsc != was.SortAsc || (hint != nil && strings.TrimSpace(hint.SortColumn) != "")) {
		tbl.SortBy(tv.SortCol, tv.SortAsc)
	}
	if was == nil || tv.Wide != was.Wide || (hint != nil && hint.Wide != nil) {
		tbl.SetWide(tv.Wide)
	}
}

func (*App) tableComponentFor(gvr *client.GVR) ResourceViewer {
	if gvr != nil {
		target := gvr.String()
		for k, mv := range customViewers {
			if k != nil && k.String() == target && mv.viewerFn != nil {
				v := mv.viewerFn(k)
				if mv.enterFn != nil {
					v.GetTable().SetEnterFn(mv.enterFn)
				}
				return v
			}
		}
	}

	return NewBrowser(gvr)
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (a *App) projectDetailView(st *workspace.State, dv workspace.DetailView, isPush bool, hint *agent.NavTarget) error {
	if !isPush {
		return nil
	}
	if a.factory == nil {
		return fmt.Errorf("navigate_view %s: no active cluster connection", dv.Kind.String())
	}

	gvr := a.detailViewGVR(st, dv, hint)
	path := dv.Ref.String()

	var comp model.Component
	switch dv.Kind {
	case workspace.DetailDescribe:
		comp = NewLiveView(a, "Describe", model.NewDescribe(gvr, path))
	case workspace.DetailYAML:
		comp = NewLiveView(a, yamlAction, model.NewYAML(gvr, path))
	case workspace.DetailEvents:
		rv := a.tableComponentFor(client.EvGVR)
		if dv.Ref.Namespace != "" {
			_ = a.switchNS(dv.Ref.Namespace)
		}
		if dv.Ref.Name != "" {
			rv.SetFilter(dv.Ref.Name, true)
		}
		comp = rv
	default:
		return fmt.Errorf("unsupported detail view kind %v", dv.Kind)
	}

	return a.inject(comp, false)
}

//nolint:gocritic // Value signature matches workspace.State snapshots.
func (a *App) projectLogView(st *workspace.State, lv workspace.LogView, prev workspace.State, hasPrev, isPush bool, hint *agent.NavTarget) error {
	if !isPush {
		prevLV, hadPrevLV := prev.Top().(workspace.LogView)
		if (!hasPrev || !hadPrevLV || lv.Filter != prevLV.Filter) || (hint != nil && (hint.ClearFilter || strings.TrimSpace(hint.Filter) != "")) {
			if top := a.Content.Top(); top != nil {
				top.SetFilter(lv.Filter, true)
			}
		}
		return nil
	}

	if a.factory == nil {
		return fmt.Errorf("navigate_view logs: no active cluster connection")
	}

	gvr := a.logViewGVR(st, lv, hint)
	var cfg config.Logger
	if a.Config != nil && a.Config.Scry != nil {
		cfg = a.Config.Scry.Logger
	}
	path := lv.Ref.Path()
	cluster := ""
	if a.fleet != nil {
		ref, err := a.ref(lv.Ref.String())
		if err != nil {
			return err
		}
		path = ref.Path
		cluster = ref.Cluster
	}
	opts := &dao.LogOptions{
		Path:          path,
		Container:     lv.Container,
		AllContainers: lv.Container == "",
		Lines:         cfg.TailCount,
		ShowTimestamp: cfg.ShowTime,
		LogBufferSize: cfg.LogBufferSize,
	}
	if a.isFleet() && cluster != "" {
		opts.Cluster = a.clusterLabel(cluster)
		opts.ClusterColor = a.clusterColor(cluster)
	}
	comp := NewLog(gvr, opts)
	comp.cluster = cluster
	if err := a.inject(comp, false); err != nil {
		return err
	}
	if lv.Filter != "" {
		comp.SetFilter(lv.Filter, true)
	}

	return nil
}

func (a *App) projectFlowView(fv workspace.FlowView, isPush bool) error {
	if !isPush {
		if fv.Namespace != "" {
			return a.switchNS(fv.Namespace)
		}
		return nil
	}
	if fv.Namespace != "" {
		if err := a.switchNS(fv.Namespace); err != nil {
			return err
		}
	}

	return a.inject(NewFlow(client.FlowGVR), false)
}

func (a *App) projectGPUView(isPush bool) error {
	if !isPush {
		return nil
	}

	return a.inject(NewGPU(client.GpuGVR), false)
}

func (a *App) projectDriftView(dv workspace.DriftView, isPush bool) error {
	if !isPush {
		return a.applyNavNamespace(dv.Namespace)
	}
	if err := a.switchNS(dv.Namespace); err != nil {
		return err
	}

	return a.inject(NewDrift(client.DriftGVR), false)
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (a *App) detailViewGVR(st *workspace.State, dv workspace.DetailView, hint *agent.NavTarget) *client.GVR {
	if dv.GVR.String() != "" {
		gvr := dv.GVR
		return &gvr
	}
	if hint != nil && strings.TrimSpace(hint.Resource) != "" {
		if gvr, _, err := a.parseNavResource(hint.Resource, hint.Namespace); err == nil && gvr != nil {
			return gvr
		}
	}
	for i := len(st.Stack) - 2; i >= 0; i-- {
		if tv, ok := st.Stack[i].(workspace.TableView); ok && tv.GVR.String() != "" {
			gvr := tv.GVR
			return &gvr
		}
	}

	return client.PodGVR
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (a *App) logViewGVR(st *workspace.State, lv workspace.LogView, hint *agent.NavTarget) *client.GVR {
	if lv.GVR.String() != "" {
		gvr := lv.GVR
		return &gvr
	}
	if hint != nil && strings.TrimSpace(hint.Resource) != "" {
		if gvr, _, err := a.parseNavResource(hint.Resource, hint.Namespace); err == nil && gvr != nil {
			return gvr
		}
	}
	if lv.Interleaved {
		for i := len(st.Stack) - 2; i >= 0; i-- {
			if tv, ok := st.Stack[i].(workspace.TableView); ok && isWorkloadNavGVR(&tv.GVR) {
				gvr := tv.GVR
				return &gvr
			}
		}
		return client.DpGVR
	}

	return client.PodGVR
}

func isWorkloadNavGVR(gvr *client.GVR) bool {
	if gvr == nil {
		return false
	}
	switch gvr.String() {
	case client.DpGVR.String(), client.StsGVR.String(), client.DsGVR.String(),
		client.RsGVR.String(), client.JobGVR.String(), client.CjGVR.String(),
		client.SvcGVR.String():
		return true
	default:
		return false
	}
}
