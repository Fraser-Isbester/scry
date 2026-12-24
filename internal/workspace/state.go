// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import (
	"slices"

	"github.com/fraser-isbester/scry/internal/client"
)

// nameUnknown is the name of a value that is not defined.
const nameUnknown = "unknown"

// DrawerState describes the layout state of the agent drawer.
type DrawerState uint8

const (
	// DrawerClosed hides the agent drawer.
	DrawerClosed DrawerState = iota
	// DrawerSide docks the agent drawer alongside the active view.
	DrawerSide
	// DrawerTakeover expands the agent drawer across the workspace.
	DrawerTakeover
)

// String returns the canonical string name of a DrawerState.
func (d DrawerState) String() string {
	switch d {
	case DrawerClosed:
		return "closed"
	case DrawerSide:
		return "side"
	case DrawerTakeover:
		return "takeover"
	default:
		return nameUnknown
	}
}

// Valid reports whether d is a defined DrawerState.
func (d DrawerState) Valid() bool {
	return d <= DrawerTakeover
}

// DetailKind identifies which detail projection is rendered by DetailView.
type DetailKind uint8

const (
	// DetailYAML renders the resource manifest as YAML.
	DetailYAML DetailKind = iota + 1
	// DetailDescribe renders a human-readable resource description.
	DetailDescribe
	// DetailEvents renders events associated with the resource.
	DetailEvents
)

// String returns the canonical string name of a DetailKind.
func (k DetailKind) String() string {
	switch k {
	case DetailYAML:
		return "yaml"
	case DetailDescribe:
		return "describe"
	case DetailEvents:
		return "events"
	default:
		return nameUnknown
	}
}

// Valid reports whether k is a defined DetailKind.
func (k DetailKind) Valid() bool {
	return k >= DetailYAML && k <= DetailEvents
}

// ViewKind identifies the concrete ViewState variant.
type ViewKind string

const (
	ViewTable  ViewKind = "table"
	ViewDetail ViewKind = "detail"
	ViewLog    ViewKind = "log"
	ViewFlow   ViewKind = "flow"
	ViewGPU    ViewKind = "gpu"
	ViewDrift  ViewKind = "drift"
)

// FleetSelection identifies the active set of cluster contexts and the primary
// context used for single-cluster defaults.
type FleetSelection struct {
	Contexts []string
	Primary  string
}

// Clone returns a deep copy of FleetSelection.
func (f FleetSelection) Clone() FleetSelection {
	return FleetSelection{
		Contexts: slices.Clone(f.Contexts),
		Primary:  f.Primary,
	}
}

// HasContext reports whether ctx is part of the selected fleet.
func (f FleetSelection) HasContext(ctx string) bool {
	return slices.Contains(f.Contexts, ctx)
}

// IsMulti reports whether more than one cluster context is selected.
func (f FleetSelection) IsMulti() bool {
	return len(f.Contexts) > 1
}

// ViewState is the closed sum type of views that can occupy the workspace stack.
type ViewState interface {
	viewState()
	ViewKind() ViewKind
	CloneView() ViewState
}

// TableView represents a resource table listing for a Kubernetes GVR.
type TableView struct {
	GVR         client.GVR
	Namespace   string
	Filter      string
	FaultsOnly  bool
	SortCol     string
	SortAsc     bool
	Wide        bool
	Grouped     bool
	SelectedRef client.ResourceRef
	MarkedRefs  []client.ResourceRef
}

func (TableView) viewState() {}

// ViewKind returns ViewTable.
func (TableView) ViewKind() ViewKind { return ViewTable }

// CloneView returns a deep copy of TableView.
//
//nolint:gocritic // Views are values: they are compared and type-asserted as such.
func (v TableView) CloneView() ViewState {
	v.MarkedRefs = slices.Clone(v.MarkedRefs)
	return v
}

// DetailView represents a single-resource detail inspection view.
type DetailView struct {
	Kind DetailKind
	Ref  client.ResourceRef
	GVR  client.GVR
}

func (DetailView) viewState() {}

// ViewKind returns ViewDetail.
func (DetailView) ViewKind() ViewKind { return ViewDetail }

// CloneView returns a copy of DetailView.
//
//nolint:gocritic // Views are values: they are compared and type-asserted as such.
func (v DetailView) CloneView() ViewState { return v }

// LogView represents a container or workload log stream view.
type LogView struct {
	Ref         client.ResourceRef
	GVR         client.GVR
	Container   string
	Interleaved bool
	Follow      bool
	Filter      string
}

func (LogView) viewState() {}

// ViewKind returns ViewLog.
func (LogView) ViewKind() ViewKind { return ViewLog }

// CloneView returns a copy of LogView.
//
//nolint:gocritic // Views are values: they are compared and type-asserted as such.
func (v LogView) CloneView() ViewState { return v }

// FlowView represents the network/mesh flow graph view.
type FlowView struct {
	Namespace string
}

func (FlowView) viewState() {}

// ViewKind returns ViewFlow.
func (FlowView) ViewKind() ViewKind { return ViewFlow }

// CloneView returns a copy of FlowView.
func (v FlowView) CloneView() ViewState { return v }

// GPUView represents the fleet GPU topology and utilization view.
type GPUView struct{}

func (GPUView) viewState() {}

// ViewKind returns ViewGPU.
func (GPUView) ViewKind() ViewKind { return ViewGPU }

// CloneView returns a copy of GPUView.
func (v GPUView) CloneView() ViewState { return v }

// DriftView represents the cross-cluster configuration drift view.
type DriftView struct {
	Namespace string
}

func (DriftView) viewState() {}

// ViewKind returns ViewDrift.
func (DriftView) ViewKind() ViewKind { return ViewDrift }

// CloneView returns a copy of DriftView.
func (v DriftView) CloneView() ViewState { return v }

// State is the complete, UI-agnostic state of a scry workspace.
type State struct {
	Revision      uint64
	WorkspaceID   string
	Fleet         FleetSelection
	Stack         []ViewState
	ActiveAgentID string
	Drawer        DrawerState
}

// Top returns the active view at the top of the stack, or nil when empty.
func (s *State) Top() ViewState {
	if len(s.Stack) == 0 {
		return nil
	}
	return s.Stack[len(s.Stack)-1]
}

// Clone returns a deep copy of State so snapshots cannot alias mutable slices.
func (s *State) Clone() State {
	cp := State{
		Revision:      s.Revision,
		WorkspaceID:   s.WorkspaceID,
		Fleet:         s.Fleet.Clone(),
		ActiveAgentID: s.ActiveAgentID,
		Drawer:        s.Drawer,
	}
	if len(s.Stack) > 0 {
		cp.Stack = make([]ViewState, len(s.Stack))
		for i, v := range s.Stack {
			if v != nil {
				cp.Stack[i] = v.CloneView()
			}
		}
	}
	return cp
}
