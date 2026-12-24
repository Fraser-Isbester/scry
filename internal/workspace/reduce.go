// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fraser-isbester/scry/internal/client"
)

var (
	// ErrIllegalTransition indicates a command is not allowed by Capabilities for the current state.
	ErrIllegalTransition = errors.New("illegal workspace transition")
	// ErrInvalidCommand indicates a nil or malformed command payload.
	ErrInvalidCommand = errors.New("invalid workspace command")
	// ErrInvalidView indicates a malformed ViewState.
	ErrInvalidView = errors.New("invalid view state")
	// ErrInvalidFleet indicates an empty or inconsistent FleetSelection.
	ErrInvalidFleet = errors.New("invalid fleet selection")
	// ErrInvalidTarget indicates a missing, empty, or out-of-fleet ResourceRef.
	ErrInvalidTarget = errors.New("invalid target resource")
	// ErrUnreachableCluster indicates a cluster context is unreachable according to Env.
	ErrUnreachableCluster = errors.New("unreachable cluster")
	// ErrGroupRow indicates an operation cannot target a multi-cluster group row.
	ErrGroupRow = errors.New("operation not allowed on multi-cluster group row")
)

// NormalizeNamespace canonicalizes namespace aliases ("", "all", "-", "*",
// "all-namespaces") to client.NamespaceAll.
func NormalizeNamespace(ns string) string {
	trimmed := strings.TrimSpace(ns)
	switch strings.ToLower(trimmed) {
	case "", client.NamespaceAll, client.ClusterScope, client.NotNamespaced, "all-namespaces":
		return client.NamespaceAll
	default:
		return trimmed
	}
}

// Reduce is the pure workspace state-transition function. It validates cmd
// against Capabilities(cur, env), applies the transition to a deep clone of
// cur, increments Revision, and returns declarative side effects.
//
//nolint:gocritic // Value signature is part of the pure reducer contract.
func Reduce(cur State, cmd Command, env Env) (State, []Effect, error) {
	if cmd == nil {
		return cur, nil, fmt.Errorf("%w: nil command", ErrInvalidCommand)
	}

	reqCap, ok := commandCapability(cmd)
	if !ok {
		return cur, nil, fmt.Errorf("%w: unknown command %T", ErrInvalidCommand, cmd)
	}

	caps := Capabilities(cur, env)
	if !caps.Has(reqCap) {
		reason := caps.DenyReason(reqCap)
		if reason == "" {
			reason = "capability unavailable"
		}
		return cur, nil, fmt.Errorf("%w: %s: %s", ErrIllegalTransition, cmd.CommandName(), reason)
	}

	next := cur.Clone()
	effects, err := applyCommand(&next, cmd, env)
	if err != nil {
		return cur, nil, err
	}

	next.Revision++
	return next, effects, nil
}

func commandCapability(cmd Command) (Capability, bool) {
	switch cmd.(type) {
	case PushView:
		return CapPushView, true
	case PopView:
		return CapPopView, true
	case SetFilter:
		return CapFilter, true
	case ClearFilter:
		return CapClearFilter, true
	case SetFaultsOnly:
		return CapFaultsOnly, true
	case SetSort:
		return CapSort, true
	case SetWide:
		return CapWide, true
	case SetGrouped:
		return CapGrouped, true
	case SetFleet:
		return CapSetFleet, true
	case SetNamespace:
		return CapSetNamespace, true
	case SelectRef:
		return CapSelectRef, true
	case ToggleMark:
		return CapMark, true
	case ClearMarks:
		return CapClearMarks, true
	case OpenDetail:
		return CapOpenDetail, true
	case OpenLogs:
		return CapOpenLogs, true
	case SetDrawer:
		return CapSetDrawer, true
	case SelectAgent:
		return CapSelectAgent, true
	default:
		return "", false
	}
}

func applyCommand(next *State, cmd Command, env Env) ([]Effect, error) {
	switch c := cmd.(type) {
	case PushView:
		return applyPushView(next, c, env)
	case PopView:
		return applyPopView(next)
	case SetFilter:
		return applySetFilter(next, c.Filter)
	case ClearFilter:
		return applySetFilter(next, "")
	case SetFaultsOnly:
		return applyTableMutation(next, func(tv *TableView) { tv.FaultsOnly = c.Enabled }, true)
	case SetSort:
		if strings.TrimSpace(c.Column) == "" {
			return nil, fmt.Errorf("%w: sort column must not be empty", ErrInvalidCommand)
		}
		return applyTableMutation(next, func(tv *TableView) {
			tv.SortCol = c.Column
			tv.SortAsc = c.Asc
		}, true)
	case SetWide:
		return applyTableMutation(next, func(tv *TableView) { tv.Wide = c.Enabled }, true)
	case SetGrouped:
		return applyTableMutation(next, func(tv *TableView) { tv.Grouped = c.Enabled }, true)
	case SetFleet:
		return applySetFleet(next, c.Fleet, env)
	case SetNamespace:
		return applySetNamespace(next, c.Namespace)
	case SelectRef:
		return applySelectRef(next, c.Ref)
	case ToggleMark:
		return applyToggleMark(next, c.Ref)
	case ClearMarks:
		return applyTableMutation(next, func(tv *TableView) { tv.MarkedRefs = nil }, false)
	case OpenDetail:
		return applyOpenDetail(next, c, env)
	case OpenLogs:
		return applyOpenLogs(next, c, env)
	case SetDrawer:
		if !c.State.Valid() {
			return nil, fmt.Errorf("%w: invalid drawer state %d", ErrInvalidCommand, c.State)
		}
		next.Drawer = c.State
		return []Effect{EffectSetDrawer{State: c.State}}, nil
	case SelectAgent:
		next.ActiveAgentID = c.AgentID
		return []Effect{EffectSelectAgent{AgentID: c.AgentID}}, nil
	default:
		return nil, fmt.Errorf("%w: unhandled command %T", ErrInvalidCommand, cmd)
	}
}

func applyPushView(next *State, c PushView, env Env) ([]Effect, error) {
	if c.View == nil {
		return nil, fmt.Errorf("%w: nil view", ErrInvalidView)
	}
	v, err := validateAndNormalizeView(c.View, next.Fleet, env)
	if err != nil {
		return nil, err
	}
	next.Stack = append(next.Stack, v)
	return viewEffect(next.Fleet, v), nil
}

func applyPopView(next *State) ([]Effect, error) {
	if len(next.Stack) <= 1 {
		return nil, fmt.Errorf("%w: cannot pop root view", ErrIllegalTransition)
	}
	next.Stack = next.Stack[:len(next.Stack)-1]
	return viewEffect(next.Fleet, next.Top()), nil
}

func applySetFilter(next *State, filter string) ([]Effect, error) {
	idx := len(next.Stack) - 1
	switch v := next.Stack[idx].(type) {
	case TableView:
		v.Filter = filter
		next.Stack[idx] = v
		return viewEffect(next.Fleet, v), nil
	case LogView:
		v.Filter = filter
		next.Stack[idx] = v
		return viewEffect(next.Fleet, v), nil
	default:
		return nil, fmt.Errorf("%w: filter not supported on %T", ErrIllegalTransition, v)
	}
}

func applyTableMutation(next *State, mutate func(*TableView), emit bool) ([]Effect, error) {
	idx := len(next.Stack) - 1
	tv, ok := next.Stack[idx].(TableView)
	if !ok {
		return nil, fmt.Errorf("%w: expected TableView, got %T", ErrIllegalTransition, next.Stack[idx])
	}
	mutate(&tv)
	next.Stack[idx] = tv
	if !emit {
		return nil, nil
	}
	return viewEffect(next.Fleet, tv), nil
}

func applySetFleet(next *State, fleet FleetSelection, env Env) ([]Effect, error) {
	if len(fleet.Contexts) == 0 {
		return nil, fmt.Errorf("%w: fleet must include at least one context", ErrInvalidFleet)
	}

	cleaned := make([]string, 0, len(fleet.Contexts))
	for _, raw := range fleet.Contexts {
		ctx := strings.TrimSpace(raw)
		if ctx == "" {
			return nil, fmt.Errorf("%w: blank context name", ErrInvalidFleet)
		}
		if !env.IsReachable(ctx) {
			return nil, fmt.Errorf("%w: context %q", ErrUnreachableCluster, ctx)
		}
		if !slices.Contains(cleaned, ctx) {
			cleaned = append(cleaned, ctx)
		}
	}

	primary := strings.TrimSpace(fleet.Primary)
	if primary == "" {
		primary = cleaned[0]
	} else if !slices.Contains(cleaned, primary) {
		return nil, fmt.Errorf("%w: primary context %q is not in fleet %v", ErrInvalidFleet, primary, cleaned)
	}

	next.Fleet = FleetSelection{
		Contexts: cleaned,
		Primary:  primary,
	}

	effects := []Effect{EffectSwitchFleet{Fleet: next.Fleet.Clone()}}
	if top := next.Top(); top != nil {
		effects = append(effects, viewEffect(next.Fleet, top)...)
	}
	return effects, nil
}

func applySetNamespace(next *State, rawNS string) ([]Effect, error) {
	ns := NormalizeNamespace(rawNS)
	idx := len(next.Stack) - 1
	switch v := next.Stack[idx].(type) {
	case TableView:
		if v.Namespace != ns {
			v.Namespace = ns
			v.SelectedRef = client.ResourceRef{}
			v.MarkedRefs = nil
		}
		next.Stack[idx] = v
		return viewEffect(next.Fleet, v), nil
	case FlowView:
		v.Namespace = ns
		next.Stack[idx] = v
		return viewEffect(next.Fleet, v), nil
	case DriftView:
		v.Namespace = ns
		next.Stack[idx] = v
		return viewEffect(next.Fleet, v), nil
	default:
		return nil, fmt.Errorf("%w: namespace not supported on %T", ErrIllegalTransition, v)
	}
}

func applySelectRef(next *State, ref client.ResourceRef) ([]Effect, error) {
	if !ref.IsZero() {
		if err := validateRefInFleet(ref, next.Fleet); err != nil {
			return nil, err
		}
	}
	return applyTableMutation(next, func(tv *TableView) {
		tv.SelectedRef = ref
	}, false)
}

func applyToggleMark(next *State, ref client.ResourceRef) ([]Effect, error) {
	if ref.IsZero() || ref.Name == "" {
		return nil, fmt.Errorf("%w: mark target must have a name", ErrInvalidTarget)
	}
	if ref.IsGroup() {
		return nil, fmt.Errorf("%w: cannot mark %q", ErrGroupRow, ref.Display())
	}
	if err := validateRefInFleet(ref, next.Fleet); err != nil {
		return nil, err
	}
	return applyTableMutation(next, func(tv *TableView) {
		if i := slices.Index(tv.MarkedRefs, ref); i >= 0 {
			tv.MarkedRefs = slices.Delete(tv.MarkedRefs, i, i+1)
			return
		}
		tv.MarkedRefs = append(tv.MarkedRefs, ref)
	}, false)
}

func applyOpenDetail(next *State, c OpenDetail, env Env) ([]Effect, error) {
	if !c.Kind.Valid() {
		return nil, fmt.Errorf("%w: invalid detail kind %d", ErrInvalidCommand, c.Kind)
	}
	tv, ok := next.Top().(TableView)
	if !ok {
		return nil, fmt.Errorf("%w: open_detail requires TableView", ErrIllegalTransition)
	}

	ref := c.Ref
	if ref.IsZero() {
		ref = tv.SelectedRef
	}
	if ref.IsZero() || ref.Name == "" {
		return nil, fmt.Errorf("%w: no resource specified or selected", ErrInvalidTarget)
	}
	if ref.IsGroup() {
		return nil, fmt.Errorf("%w: cannot open detail for %q", ErrGroupRow, ref.Display())
	}
	if err := validateRefInFleet(ref, next.Fleet); err != nil {
		return nil, err
	}
	if ref.IsQualified() && !env.IsReachable(ref.Cluster) {
		return nil, fmt.Errorf("%w: context %q", ErrUnreachableCluster, ref.Cluster)
	}

	dv := DetailView{Kind: c.Kind, Ref: ref, GVR: tv.GVR}
	next.Stack = append(next.Stack, dv)
	return viewEffect(next.Fleet, dv), nil
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func applyOpenLogs(next *State, c OpenLogs, env Env) ([]Effect, error) {
	tv, ok := next.Top().(TableView)
	if !ok {
		return nil, fmt.Errorf("%w: open_logs requires TableView", ErrIllegalTransition)
	}

	ref := c.Ref
	if ref.IsZero() {
		ref = tv.SelectedRef
	}
	if ref.IsZero() || ref.Name == "" {
		return nil, fmt.Errorf("%w: no resource specified or selected", ErrInvalidTarget)
	}
	if ref.IsGroup() && !c.Interleaved {
		return nil, fmt.Errorf("%w: non-interleaved logs require a single cluster resource, got %q", ErrGroupRow, ref.Display())
	}
	if err := validateRefInFleet(ref, next.Fleet); err != nil {
		return nil, err
	}
	if ref.IsQualified() && !env.IsReachable(ref.Cluster) {
		return nil, fmt.Errorf("%w: context %q", ErrUnreachableCluster, ref.Cluster)
	}

	lv := LogView{
		Ref:         ref,
		GVR:         tv.GVR,
		Container:   c.Container,
		Interleaved: c.Interleaved,
		Follow:      c.Follow,
		Filter:      c.Filter,
	}
	next.Stack = append(next.Stack, lv)
	return viewEffect(next.Fleet, lv), nil
}

func validateAndNormalizeView(view ViewState, fleet FleetSelection, env Env) (ViewState, error) {
	switch v := view.(type) {
	case TableView:
		if v.GVR.String() == "" {
			return nil, fmt.Errorf("%w: table view requires a non-empty GVR", ErrInvalidView)
		}
		v.Namespace = NormalizeNamespace(v.Namespace)
		if !v.SelectedRef.IsZero() {
			if err := validateRefInFleet(v.SelectedRef, fleet); err != nil {
				return nil, err
			}
		}
		for _, m := range v.MarkedRefs {
			if m.IsZero() || m.Name == "" {
				return nil, fmt.Errorf("%w: marked ref must have a name", ErrInvalidTarget)
			}
			if m.IsGroup() {
				return nil, fmt.Errorf("%w: cannot mark %q", ErrGroupRow, m.Display())
			}
			if err := validateRefInFleet(m, fleet); err != nil {
				return nil, err
			}
		}
		return v.CloneView(), nil
	case DetailView:
		if !v.Kind.Valid() {
			return nil, fmt.Errorf("%w: invalid detail kind %d", ErrInvalidView, v.Kind)
		}
		if v.Ref.IsZero() || v.Ref.Name == "" {
			return nil, fmt.Errorf("%w: detail view requires a target resource", ErrInvalidTarget)
		}
		if v.Ref.IsGroup() {
			return nil, fmt.Errorf("%w: detail view cannot target group row %q", ErrGroupRow, v.Ref.Display())
		}
		if err := validateRefInFleet(v.Ref, fleet); err != nil {
			return nil, err
		}
		if v.Ref.IsQualified() && !env.IsReachable(v.Ref.Cluster) {
			return nil, fmt.Errorf("%w: context %q", ErrUnreachableCluster, v.Ref.Cluster)
		}
		return v, nil
	case LogView:
		if v.Ref.IsZero() || v.Ref.Name == "" {
			return nil, fmt.Errorf("%w: log view requires a target resource", ErrInvalidTarget)
		}
		if v.Ref.IsGroup() && !v.Interleaved {
			return nil, fmt.Errorf("%w: non-interleaved log view cannot target group row %q", ErrGroupRow, v.Ref.Display())
		}
		if err := validateRefInFleet(v.Ref, fleet); err != nil {
			return nil, err
		}
		if v.Ref.IsQualified() && !env.IsReachable(v.Ref.Cluster) {
			return nil, fmt.Errorf("%w: context %q", ErrUnreachableCluster, v.Ref.Cluster)
		}
		return v, nil
	case FlowView:
		v.Namespace = NormalizeNamespace(v.Namespace)
		return v, nil
	case GPUView:
		return v, nil
	case DriftView:
		v.Namespace = NormalizeNamespace(v.Namespace)
		return v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported view type %T", ErrInvalidView, view)
	}
}

func validateRefInFleet(ref client.ResourceRef, fleet FleetSelection) error {
	if ref.Name == "" {
		return fmt.Errorf("%w: resource name must not be empty", ErrInvalidTarget)
	}
	if ref.IsQualified() && len(fleet.Contexts) > 0 && !fleet.HasContext(ref.Cluster) {
		return fmt.Errorf("%w: cluster %q is not in active fleet %v", ErrInvalidTarget, ref.Cluster, fleet.Contexts)
	}
	return nil
}

func viewEffect(fleet FleetSelection, view ViewState) []Effect {
	if view == nil {
		return nil
	}
	fl := fleet.Clone()
	switch v := view.(type) {
	case TableView:
		return []Effect{EffectSubscribeTable{Fleet: fl, View: v.CloneView().(TableView)}}
	case DetailView:
		return []Effect{EffectFetchDetail{Fleet: fl, View: v}}
	case LogView:
		return []Effect{EffectStreamLogs{Fleet: fl, View: v}}
	case FlowView:
		return []Effect{EffectSubscribeFlow{Fleet: fl, View: v}}
	case GPUView:
		return []Effect{EffectSubscribeGPU{Fleet: fl}}
	case DriftView:
		return []Effect{EffectSubscribeDrift{Fleet: fl, View: v}}
	default:
		return nil
	}
}
