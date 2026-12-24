// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import (
	"fmt"
	"maps"
	"slices"

	"github.com/fraser-isbester/scry/internal/client"
)

// Capability identifies an action that may be legal in a given (State, Env).
// It serves as the single source of truth for both TUI hints and agent prompt
// validation.
type Capability string

const (
	CapPushView       Capability = "push_view"
	CapPopView        Capability = "pop_view"
	CapFilter         Capability = "filter"
	CapClearFilter    Capability = "clear_filter"
	CapFaultsOnly     Capability = "faults_only"
	CapSort           Capability = "sort"
	CapWide           Capability = "wide"
	CapGrouped        Capability = "grouped"
	CapSetFleet       Capability = "set_fleet"
	CapSetNamespace   Capability = "set_namespace"
	CapSelectRef      Capability = "select_ref"
	CapMark           Capability = "mark"
	CapClearMarks     Capability = "clear_marks"
	CapOpenDetail     Capability = "open_detail"
	CapOpenLogs       Capability = "open_logs"
	CapSetDrawer      Capability = "set_drawer"
	CapSelectAgent    Capability = "select_agent"
	CapMutateSelected Capability = "mutate_selected"
)

// ViewMeta carries optional resource-level metadata about the current top view.
type ViewMeta struct {
	// Namespaced overrides whether the active TableView supports namespace switching.
	// Nil defaults to true.
	Namespaced *bool
	// SupportsLogs overrides whether the active TableView supports opening logs.
	// Nil defaults to true.
	SupportsLogs *bool
	// Writable overrides whether the active view's resource supports mutations.
	// Nil defaults to true (still gated by cluster read-only and group-row checks).
	Writable *bool
}

// Env supplies external cluster and resource metadata to Capabilities and Reduce.
type Env struct {
	// ReadOnlyContexts marks cluster contexts that forbid mutations.
	ReadOnlyContexts map[string]bool
	// ReachableContexts records known cluster reachability. When non-nil, any
	// context not present with value true is treated as unreachable.
	ReachableContexts map[string]bool
	// View describes metadata about the active top-of-stack view.
	View ViewMeta
}

// IsReadOnly reports whether ctx is configured read-only.
func (e Env) IsReadOnly(ctx string) bool {
	return e.ReadOnlyContexts[ctx]
}

// IsReachable reports whether ctx is reachable according to Env.
// When ReachableContexts is nil, reachability is unconstrained.
func (e Env) IsReachable(ctx string) bool {
	if e.ReachableContexts == nil {
		return true
	}
	return e.ReachableContexts[ctx]
}

// BoolPtr is a convenience helper for constructing optional ViewMeta booleans.
func BoolPtr(v bool) *bool { return &v }

// CapabilitySet holds the exact set of legal capabilities for a (State, Env)
// pair together with human-readable denial reasons for unavailable capabilities.
type CapabilitySet struct {
	allowed map[Capability]bool
	reasons map[Capability]string
}

// NewCapabilitySet constructs a CapabilitySet from explicit allowed capabilities
// and per-capability denial reasons (e.g. decoded from a remote server snapshot).
func NewCapabilitySet(allowed []Capability, denied map[Capability]string) CapabilitySet {
	cs := CapabilitySet{
		allowed: make(map[Capability]bool, len(allowed)),
		reasons: make(map[Capability]string, len(denied)),
	}
	for _, c := range allowed {
		cs.allowed[c] = true
	}
	for c, reason := range denied {
		if !cs.allowed[c] && reason != "" {
			cs.reasons[c] = reason
		}
	}
	return cs
}

// Has reports whether c is legal.
func (cs CapabilitySet) Has(c Capability) bool {
	return cs.allowed[c]
}

// DenyReason returns the reason c is disallowed, or "" if c is allowed.
func (cs CapabilitySet) DenyReason(c Capability) string {
	if cs.allowed[c] {
		return ""
	}
	return cs.reasons[c]
}

// List returns all allowed capabilities in deterministic sorted order.
func (cs CapabilitySet) List() []Capability {
	out := make([]Capability, 0, len(cs.allowed))
	for c, ok := range cs.allowed {
		if ok {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// Clone returns a deep copy of CapabilitySet.
func (cs CapabilitySet) Clone() CapabilitySet {
	return CapabilitySet{
		allowed: maps.Clone(cs.allowed),
		reasons: maps.Clone(cs.reasons),
	}
}

func (cs *CapabilitySet) allow(c Capability) {
	cs.allowed[c] = true
	delete(cs.reasons, c)
}

func (cs *CapabilitySet) deny(c Capability, reason string) {
	delete(cs.allowed, c)
	cs.reasons[c] = reason
}

// Capabilities computes the exact legal capabilities for state under env.
//
//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func Capabilities(state State, env Env) CapabilitySet {
	cs := CapabilitySet{
		allowed: make(map[Capability]bool, 18),
		reasons: make(map[Capability]string, 18),
	}

	// Global workspace commands are always legal.
	cs.allow(CapPushView)
	cs.allow(CapSetFleet)
	cs.allow(CapSetDrawer)
	cs.allow(CapSelectAgent)

	if len(state.Stack) > 1 {
		cs.allow(CapPopView)
	} else {
		cs.deny(CapPopView, "cannot pop the root view from the stack")
	}

	top := state.Top()
	if top == nil {
		denyAllViewCaps(&cs, "no active view on stack")
		return cs
	}

	switch v := top.(type) {
	case TableView:
		computeTableCapabilities(&cs, &state, &v, env)
	case DetailView:
		denyAllViewCaps(&cs, "not supported on detail view")
		computeMutateCapability(&cs, &state, v.Ref, env)
	case LogView:
		denyAllViewCaps(&cs, "not supported on log view")
		cs.allow(CapFilter)
		cs.allow(CapClearFilter)
	case FlowView:
		denyAllViewCaps(&cs, "not supported on flow view")
		cs.allow(CapSetNamespace)
	case GPUView:
		denyAllViewCaps(&cs, "not supported on gpu view")
	case DriftView:
		denyAllViewCaps(&cs, "not supported on drift view")
		cs.allow(CapSetNamespace)
	default:
		denyAllViewCaps(&cs, fmt.Sprintf("unsupported view kind %T", top))
	}

	return cs
}

func denyAllViewCaps(cs *CapabilitySet, reason string) {
	viewCaps := []Capability{
		CapFilter,
		CapClearFilter,
		CapFaultsOnly,
		CapSort,
		CapWide,
		CapGrouped,
		CapSetNamespace,
		CapSelectRef,
		CapMark,
		CapClearMarks,
		CapOpenDetail,
		CapOpenLogs,
		CapMutateSelected,
	}
	for _, c := range viewCaps {
		cs.deny(c, reason)
	}
}

func computeTableCapabilities(cs *CapabilitySet, state *State, tv *TableView, env Env) {
	cs.allow(CapFilter)
	cs.allow(CapClearFilter)
	cs.allow(CapFaultsOnly)
	cs.allow(CapSort)
	cs.allow(CapWide)
	cs.allow(CapGrouped)
	cs.allow(CapSelectRef)
	cs.allow(CapMark)
	cs.allow(CapClearMarks)
	cs.allow(CapOpenDetail)

	if env.View.Namespaced != nil && !*env.View.Namespaced {
		cs.deny(CapSetNamespace, "resource is cluster-scoped")
	} else {
		cs.allow(CapSetNamespace)
	}

	if env.View.SupportsLogs != nil && !*env.View.SupportsLogs {
		cs.deny(CapOpenLogs, "resource does not support logs")
	} else {
		cs.allow(CapOpenLogs)
	}

	computeMutateCapability(cs, state, tv.SelectedRef, env)
}

func computeMutateCapability(cs *CapabilitySet, state *State, ref client.ResourceRef, env Env) {
	if env.View.Writable != nil && !*env.View.Writable {
		cs.deny(CapMutateSelected, "resource is not writable")
		return
	}
	if ref.IsZero() || ref.Name == "" {
		cs.deny(CapMutateSelected, "no resource selected")
		return
	}
	if ref.IsGroup() {
		cs.deny(CapMutateSelected, "multi-cluster group rows cannot be mutated")
		return
	}

	cluster := ref.Cluster
	if cluster == "" {
		cluster = state.Fleet.Primary
	}
	if cluster == "" {
		cs.deny(CapMutateSelected, "no target cluster resolved")
		return
	}
	if env.IsReadOnly(cluster) {
		cs.deny(CapMutateSelected, fmt.Sprintf("cluster %q is read-only", cluster))
		return
	}
	if !env.IsReachable(cluster) {
		cs.deny(CapMutateSelected, fmt.Sprintf("cluster %q is unreachable", cluster))
		return
	}

	cs.allow(CapMutateSelected)
}
