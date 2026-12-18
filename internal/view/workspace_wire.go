// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/remote"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
	"github.com/fraser-isbester/bosun/internal/workspace"
)

const defaultWorkspaceID = "default"

// workspaceState holds the App's local Workspace FSM store and optional remote
// gRPC workspace attachment.
type workspaceState struct {
	wsMu          sync.RWMutex
	wsStore       *workspace.Store
	remoteClient  *remote.Client
	remoteNav     *remote.WorkspaceNavigator
	remoteWSID    string
	remoteCtx     context.Context
	remoteCancel  context.CancelFunc
	lastProjected workspace.State
	hasProjected  bool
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
			return workspace.Capabilities(remote.WorkspaceStateFromProto(last), a.workspaceEnv())
		}
	}

	return a.WorkspaceStore().Capabilities()
}

// AttachRemote attaches the TUI to a bosun core server workspace over gRPC and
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

	a.wsMu.Lock()
	if a.remoteCancel != nil {
		a.remoteCancel()
	}
	a.remoteClient = c
	a.remoteNav = rnav
	a.remoteWSID = wsID
	a.remoteCtx = ctx
	a.remoteCancel = cancel
	a.wsMu.Unlock()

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
			a.wsMu.Lock()
			if a.remoteNav == rnav {
				a.remoteClient = nil
				a.remoteNav = nil
				a.remoteWSID = ""
				a.remoteCtx = nil
				a.remoteCancel = nil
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
	stream, err := ws.WatchWorkspace(ctx, &bosunv1.WatchWorkspaceRequest{
		WorkspaceId: workspaceID,
	})
	if err != nil {
		return
	}

	for {
		ev, err := stream.Recv()
		if err != nil {
			return
		}
		pb := ev.GetState()
		if pb == nil {
			continue
		}
		rnav.UpdateState(pb)
		a.applyWorkspaceState(remote.WorkspaceStateFromProto(pb))
	}
}

// workspaceContext formats the live workspace ViewState and its exact legal
// Capabilities for inclusion in the agent's <bosun> prompt block.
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
			primary := a.Config.Bosun.ActiveContextName()
			if primary == "" || !slices.Contains(fs.Contexts, primary) {
				primary = fs.Contexts[0]
			}
			st.Fleet = workspace.FleetSelection{
				Contexts: slices.Clone(fs.Contexts),
				Primary:  primary,
			}
		} else if ctxName := a.Config.Bosun.ActiveContextName(); ctxName != "" {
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
		var path string
		if v.model != nil {
			path = v.model.GetPath()
		}
		return workspace.LogView{
			Ref:    client.ParseResourceRef(path),
			Follow: true,
		}
	case *LiveView:
		kind := workspace.DetailDescribe
		if strings.EqualFold(v.Name(), yamlAction) {
			kind = workspace.DetailYAML
		}
		var path string
		if v.model != nil {
			path = v.model.GetPath()
		}
		return workspace.DetailView{
			Kind: kind,
			Ref:  client.ParseResourceRef(path),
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
		}
		if tbl := topTable(c); tbl != nil {
			tv.FaultsOnly = tbl.Toast()
			tv.Wide = tbl.Wide()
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
		} else if ctxName := a.Config.Bosun.ActiveContextName(); ctxName != "" && a.Config.IsReadOnlyFor(ctxName) {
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
	prev := a.lastProjected
	hasPrev := a.hasProjected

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
		pops := len(prev.Stack) - len(st.Stack)
		for range pops {
			if a.Content.Empty() {
				break
			}
			a.PrevCmd(nil)
		}
		a.lastProjected = st.Clone()
		a.hasProjected = true
		if tv, ok := st.Top().(workspace.TableView); ok {
			return a.applyTableProjectionOptions(tv, prev, true, hint)
		}
		return nil
	}

	top := st.Top()
	if top == nil {
		a.lastProjected = st.Clone()
		a.hasProjected = true
		return nil
	}

	isPush := a.Content.Top() == nil
	if !isPush && hasPrev {
		if len(st.Stack) > len(prev.Stack) || !sameViewIdentity(prev.Top(), top) {
			isPush = true
		}
	}
	if !isPush && !hasPrev && hint != nil && strings.TrimSpace(hint.View) != "" {
		isPush = true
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

	a.lastProjected = st.Clone()
	a.hasProjected = true

	return nil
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
		return va.Kind == vb.Kind && va.Ref == vb.Ref
	case workspace.LogView:
		vb := b.(workspace.LogView)
		return va.Ref == vb.Ref && va.Container == vb.Container && va.Interleaved == vb.Interleaved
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
		if tbl := topTable(a.Content.Top()); tbl != nil {
			tbl.SetToast(tv.FaultsOnly)
			if tv.SortCol != "" {
				tbl.SortBy(tv.SortCol, tv.SortAsc)
			}
			tbl.SetWide(tv.Wide)
		}
		if tv.Grouped || (hint != nil && hint.Grouped != nil) {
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
		if !hadPrevTV || tv.FaultsOnly != prevTV.FaultsOnly || (hint != nil && hint.FaultsOnly != nil) {
			tbl.SetToast(tv.FaultsOnly)
		}
		if tv.SortCol != "" && (!hadPrevTV || tv.SortCol != prevTV.SortCol || tv.SortAsc != prevTV.SortAsc || (hint != nil && strings.TrimSpace(hint.SortColumn) != "")) {
			tbl.SortBy(tv.SortCol, tv.SortAsc)
		}
		if !hadPrevTV || tv.Wide != prevTV.Wide || (hint != nil && hint.Wide != nil) {
			tbl.SetWide(tv.Wide)
		}
	}

	groupedChanged := hadPrevTV && tv.Grouped != prevTV.Grouped
	if groupedChanged || (hint != nil && hint.Grouped != nil) {
		a.setGrouping(tv.Grouped)
		a.refreshViews()
		a.flashGrouping(tv.Grouped)
	}

	return nil
}

func (a *App) tableComponentFor(gvr *client.GVR) ResourceViewer {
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

func (a *App) projectDetailView(st *workspace.State, dv workspace.DetailView, isPush bool, hint *agent.NavTarget) error {
	if !isPush {
		return nil
	}
	if a.factory == nil {
		return fmt.Errorf("navigate_view %s: no active cluster connection", dv.Kind.String())
	}

	gvr := a.detailViewGVR(st, hint)
	path := dv.Ref.Path()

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
	if a.Config != nil && a.Config.Bosun != nil {
		cfg = a.Config.Bosun.Logger
	}
	opts := &dao.LogOptions{
		Path:          lv.Ref.Path(),
		Container:     lv.Container,
		AllContainers: lv.Container == "",
		Lines:         cfg.TailCount,
		ShowTimestamp: cfg.ShowTime,
		LogBufferSize: cfg.LogBufferSize,
	}
	comp := NewLog(gvr, opts)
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

func (a *App) detailViewGVR(st *workspace.State, hint *agent.NavTarget) *client.GVR {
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

func (a *App) logViewGVR(st *workspace.State, lv workspace.LogView, hint *agent.NavTarget) *client.GVR {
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
