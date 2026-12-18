// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import "github.com/fraser-isbester/bosun/internal/client"

// Command is the closed sum type of state-transition inputs handled by Reduce.
type Command interface {
	command()
	CommandName() string
}

// PushView pushes a new view onto the workspace navigation stack.
type PushView struct {
	View ViewState
}

func (PushView) command() {}

// CommandName returns "push_view".
func (PushView) CommandName() string { return "push_view" }

// PopView pops the top view from the workspace navigation stack.
type PopView struct{}

func (PopView) command() {}

// CommandName returns "pop_view".
func (PopView) CommandName() string { return "pop_view" }

// SetFilter updates the text filter on the active view.
type SetFilter struct {
	Filter string
}

func (SetFilter) command() {}

// CommandName returns "set_filter".
func (SetFilter) CommandName() string { return "set_filter" }

// ClearFilter clears the text filter on the active view.
type ClearFilter struct{}

func (ClearFilter) command() {}

// CommandName returns "clear_filter".
func (ClearFilter) CommandName() string { return "clear_filter" }

// SetFaultsOnly toggles faults-only filtering on a TableView.
type SetFaultsOnly struct {
	Enabled bool
}

func (SetFaultsOnly) command() {}

// CommandName returns "set_faults_only".
func (SetFaultsOnly) CommandName() string { return "set_faults_only" }

// SetSort updates the sort column and direction on a TableView.
type SetSort struct {
	Column string
	Asc    bool
}

func (SetSort) command() {}

// CommandName returns "set_sort".
func (SetSort) CommandName() string { return "set_sort" }

// SetWide toggles wide column display on a TableView.
type SetWide struct {
	Enabled bool
}

func (SetWide) command() {}

// CommandName returns "set_wide".
func (SetWide) CommandName() string { return "set_wide" }

// SetGrouped toggles multi-cluster row grouping on a TableView.
type SetGrouped struct {
	Enabled bool
}

func (SetGrouped) command() {}

// CommandName returns "set_grouped".
func (SetGrouped) CommandName() string { return "set_grouped" }

// SetFleet replaces the active fleet cluster selection.
type SetFleet struct {
	Fleet FleetSelection
}

func (SetFleet) command() {}

// CommandName returns "set_fleet".
func (SetFleet) CommandName() string { return "set_fleet" }

// SetNamespace updates the active namespace on namespace-scoped views.
type SetNamespace struct {
	Namespace string
}

func (SetNamespace) command() {}

// CommandName returns "set_namespace".
func (SetNamespace) CommandName() string { return "set_namespace" }

// SelectRef sets or clears the selected resource row on a TableView.
type SelectRef struct {
	Ref client.ResourceRef
}

func (SelectRef) command() {}

// CommandName returns "select_ref".
func (SelectRef) CommandName() string { return "select_ref" }

// ToggleMark adds or removes a resource from the marked set on a TableView.
type ToggleMark struct {
	Ref client.ResourceRef
}

func (ToggleMark) command() {}

// CommandName returns "toggle_mark".
func (ToggleMark) CommandName() string { return "toggle_mark" }

// ClearMarks clears all marked resources on a TableView.
type ClearMarks struct{}

func (ClearMarks) command() {}

// CommandName returns "clear_marks".
func (ClearMarks) CommandName() string { return "clear_marks" }

// OpenDetail pushes a DetailView for Ref (or the TableView's SelectedRef if zero).
type OpenDetail struct {
	Kind DetailKind
	Ref  client.ResourceRef
}

func (OpenDetail) command() {}

// CommandName returns "open_detail".
func (OpenDetail) CommandName() string { return "open_detail" }

// OpenLogs pushes a LogView for Ref (or the TableView's SelectedRef if zero).
type OpenLogs struct {
	Ref         client.ResourceRef
	Container   string
	Interleaved bool
	Follow      bool
	Filter      string
}

func (OpenLogs) command() {}

// CommandName returns "open_logs".
func (OpenLogs) CommandName() string { return "open_logs" }

// SetDrawer changes the agent drawer layout state.
type SetDrawer struct {
	State DrawerState
}

func (SetDrawer) command() {}

// CommandName returns "set_drawer".
func (SetDrawer) CommandName() string { return "set_drawer" }

// SelectAgent selects the active agent session ID (empty clears selection).
type SelectAgent struct {
	AgentID string
}

func (SelectAgent) command() {}

// CommandName returns "select_agent".
func (SelectAgent) CommandName() string { return "select_agent" }

// Effect is the closed sum type of declarative side effects emitted by Reduce.
type Effect interface {
	effect()
	EffectName() string
}

// EffectSubscribeTable instructs the runtime to subscribe to table updates.
type EffectSubscribeTable struct {
	Fleet FleetSelection
	View  TableView
}

func (EffectSubscribeTable) effect() {}

// EffectName returns "subscribe_table".
func (EffectSubscribeTable) EffectName() string { return "subscribe_table" }

// EffectStreamLogs instructs the runtime to open or update a log stream.
type EffectStreamLogs struct {
	Fleet FleetSelection
	View  LogView
}

func (EffectStreamLogs) effect() {}

// EffectName returns "stream_logs".
func (EffectStreamLogs) EffectName() string { return "stream_logs" }

// EffectFetchDetail instructs the runtime to fetch resource detail content.
type EffectFetchDetail struct {
	Fleet FleetSelection
	View  DetailView
}

func (EffectFetchDetail) effect() {}

// EffectName returns "fetch_detail".
func (EffectFetchDetail) EffectName() string { return "fetch_detail" }

// EffectSubscribeFlow instructs the runtime to subscribe to flow graph updates.
type EffectSubscribeFlow struct {
	Fleet FleetSelection
	View  FlowView
}

func (EffectSubscribeFlow) effect() {}

// EffectName returns "subscribe_flow".
func (EffectSubscribeFlow) EffectName() string { return "subscribe_flow" }

// EffectSubscribeGPU instructs the runtime to subscribe to GPU telemetry updates.
type EffectSubscribeGPU struct {
	Fleet FleetSelection
}

func (EffectSubscribeGPU) effect() {}

// EffectName returns "subscribe_gpu".
func (EffectSubscribeGPU) EffectName() string { return "subscribe_gpu" }

// EffectSubscribeDrift instructs the runtime to subscribe to drift analysis updates.
type EffectSubscribeDrift struct {
	Fleet FleetSelection
	View  DriftView
}

func (EffectSubscribeDrift) effect() {}

// EffectName returns "subscribe_drift".
func (EffectSubscribeDrift) EffectName() string { return "subscribe_drift" }

// EffectSwitchFleet instructs the runtime to activate the given fleet selection.
type EffectSwitchFleet struct {
	Fleet FleetSelection
}

func (EffectSwitchFleet) effect() {}

// EffectName returns "switch_fleet".
func (EffectSwitchFleet) EffectName() string { return "switch_fleet" }

// EffectSetDrawer instructs the runtime to update the drawer presentation.
type EffectSetDrawer struct {
	State DrawerState
}

func (EffectSetDrawer) effect() {}

// EffectName returns "set_drawer".
func (EffectSetDrawer) EffectName() string { return "set_drawer" }

// EffectSelectAgent instructs the runtime to focus the given agent session.
type EffectSelectAgent struct {
	AgentID string
}

func (EffectSelectAgent) effect() {}

// EffectName returns "select_agent".
func (EffectSelectAgent) EffectName() string { return "select_agent" }
