// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/fleet"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	modeSafety = "safety"
	modeAuto   = "auto"
	modeDanger = "danger"

	decisionDeny           = "deny"
	decisionApproveOnce    = "approve_once"
	decisionApproveContext = "approve_context"
)

var capabilityMap = []struct {
	ws workspace.Capability
	pb scryv1.Capability
}{
	{workspace.CapPushView, scryv1.Capability_CAPABILITY_PUSH_VIEW},
	{workspace.CapPopView, scryv1.Capability_CAPABILITY_POP_VIEW},
	{workspace.CapFilter, scryv1.Capability_CAPABILITY_FILTER},
	{workspace.CapClearFilter, scryv1.Capability_CAPABILITY_CLEAR_FILTER},
	{workspace.CapFaultsOnly, scryv1.Capability_CAPABILITY_FAULTS_ONLY},
	{workspace.CapSort, scryv1.Capability_CAPABILITY_SORT},
	{workspace.CapWide, scryv1.Capability_CAPABILITY_WIDE},
	{workspace.CapGrouped, scryv1.Capability_CAPABILITY_GROUPED},
	{workspace.CapSetFleet, scryv1.Capability_CAPABILITY_SET_FLEET},
	{workspace.CapSetNamespace, scryv1.Capability_CAPABILITY_SET_NAMESPACE},
	{workspace.CapSelectRef, scryv1.Capability_CAPABILITY_SELECT_REF},
	{workspace.CapMark, scryv1.Capability_CAPABILITY_MARK_REF},
	{workspace.CapClearMarks, scryv1.Capability_CAPABILITY_CLEAR_MARKS},
	{workspace.CapOpenDetail, scryv1.Capability_CAPABILITY_OPEN_DETAIL},
	{workspace.CapOpenLogs, scryv1.Capability_CAPABILITY_OPEN_LOGS},
	{workspace.CapMutateSelected, scryv1.Capability_CAPABILITY_MUTATE},
	{workspace.CapSetDrawer, scryv1.Capability_CAPABILITY_SET_DRAWER},
	{workspace.CapSelectAgent, scryv1.Capability_CAPABILITY_SELECT_AGENT},
}

// ResourceRefToProto converts a client.ResourceRef into its protobuf form.
func ResourceRefToProto(ref client.ResourceRef) *scryv1.ResourceRef {
	if ref.IsZero() {
		return nil
	}

	return &scryv1.ResourceRef{
		Cluster:   ref.Cluster,
		Namespace: ref.Namespace,
		Name:      ref.Name,
		Group:     ref.Group,
	}
}

// ResourceRefFromProto converts a protobuf ResourceRef into a client.ResourceRef.
func ResourceRefFromProto(pb *scryv1.ResourceRef) client.ResourceRef {
	if pb == nil {
		return client.ResourceRef{}
	}

	return client.ResourceRef{
		Cluster:   pb.GetCluster(),
		Namespace: pb.GetNamespace(),
		Name:      pb.GetName(),
		Group:     pb.GetGroup(),
	}
}

// FleetSelectionToProto converts a workspace.FleetSelection into protobuf.
func FleetSelectionToProto(sel workspace.FleetSelection) *scryv1.FleetSelection {
	return &scryv1.FleetSelection{
		Contexts: slices.Clone(sel.Contexts),
		Primary:  sel.Primary,
	}
}

// FleetSelectionFromProto converts a protobuf FleetSelection into workspace.FleetSelection.
func FleetSelectionFromProto(pb *scryv1.FleetSelection) workspace.FleetSelection {
	if pb == nil {
		return workspace.FleetSelection{}
	}

	return workspace.FleetSelection{
		Contexts: slices.Clone(pb.GetContexts()),
		Primary:  pb.GetPrimary(),
	}
}

// DrawerStateToProto converts a workspace.DrawerState into protobuf.
func DrawerStateToProto(d workspace.DrawerState) scryv1.DrawerState {
	switch d {
	case workspace.DrawerClosed:
		return scryv1.DrawerState_DRAWER_STATE_CLOSED
	case workspace.DrawerSide:
		return scryv1.DrawerState_DRAWER_STATE_SIDE
	case workspace.DrawerTakeover:
		return scryv1.DrawerState_DRAWER_STATE_TAKEOVER
	default:
		return scryv1.DrawerState_DRAWER_STATE_UNSPECIFIED
	}
}

// DrawerStateFromProto converts a protobuf DrawerState into workspace.DrawerState.
func DrawerStateFromProto(d scryv1.DrawerState) (workspace.DrawerState, error) {
	switch d {
	case scryv1.DrawerState_DRAWER_STATE_CLOSED:
		return workspace.DrawerClosed, nil
	case scryv1.DrawerState_DRAWER_STATE_SIDE:
		return workspace.DrawerSide, nil
	case scryv1.DrawerState_DRAWER_STATE_TAKEOVER:
		return workspace.DrawerTakeover, nil
	default:
		return 0, fmt.Errorf("unspecified or unknown drawer state: %v", d)
	}
}

// DetailKindToProto converts a workspace.DetailKind into protobuf.
func DetailKindToProto(k workspace.DetailKind) scryv1.DetailKind {
	switch k {
	case workspace.DetailYAML:
		return scryv1.DetailKind_DETAIL_KIND_YAML
	case workspace.DetailDescribe:
		return scryv1.DetailKind_DETAIL_KIND_DESCRIBE
	case workspace.DetailEvents:
		return scryv1.DetailKind_DETAIL_KIND_EVENTS
	default:
		return scryv1.DetailKind_DETAIL_KIND_UNSPECIFIED
	}
}

// DetailKindFromProto converts a protobuf DetailKind into workspace.DetailKind.
func DetailKindFromProto(k scryv1.DetailKind) (workspace.DetailKind, error) {
	switch k {
	case scryv1.DetailKind_DETAIL_KIND_YAML:
		return workspace.DetailYAML, nil
	case scryv1.DetailKind_DETAIL_KIND_DESCRIBE:
		return workspace.DetailDescribe, nil
	case scryv1.DetailKind_DETAIL_KIND_EVENTS:
		return workspace.DetailEvents, nil
	default:
		return 0, fmt.Errorf("unspecified or unknown detail kind: %v", k)
	}
}

// ViewStateToProto converts a workspace.ViewState into protobuf.
func ViewStateToProto(v workspace.ViewState) *scryv1.ViewState {
	if v == nil {
		return nil
	}

	switch tv := v.(type) {
	case workspace.TableView:
		marked := make([]*scryv1.ResourceRef, 0, len(tv.MarkedRefs))
		for _, r := range tv.MarkedRefs {
			marked = append(marked, ResourceRefToProto(r))
		}
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Table{
				Table: &scryv1.TableViewState{
					Gvr:         tv.GVR.String(),
					Namespace:   tv.Namespace,
					Filter:      tv.Filter,
					FaultsOnly:  tv.FaultsOnly,
					SortCol:     tv.SortCol,
					SortAsc:     tv.SortAsc,
					Wide:        tv.Wide,
					Grouped:     tv.Grouped,
					SelectedRef: ResourceRefToProto(tv.SelectedRef),
					MarkedRefs:  marked,
				},
			},
		}
	case workspace.DetailView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Detail{
				Detail: &scryv1.DetailViewState{
					Kind: DetailKindToProto(tv.Kind),
					Ref:  ResourceRefToProto(tv.Ref),
					Gvr:  tv.GVR.String(),
				},
			},
		}
	case workspace.LogView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Log{
				Log: &scryv1.LogViewState{
					Ref:         ResourceRefToProto(tv.Ref),
					Container:   tv.Container,
					Interleaved: tv.Interleaved,
					Follow:      tv.Follow,
					Filter:      tv.Filter,
					Gvr:         tv.GVR.String(),
				},
			},
		}
	case workspace.FlowView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Flow{
				Flow: &scryv1.FlowViewState{Namespace: tv.Namespace},
			},
		}
	case workspace.GPUView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Gpu{Gpu: &scryv1.GpuViewState{}},
		}
	case workspace.DriftView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Drift{
				Drift: &scryv1.DriftViewState{Namespace: tv.Namespace},
			},
		}
	default:
		return nil
	}
}

// ViewStateFromProto converts a protobuf ViewState into workspace.ViewState.
func ViewStateFromProto(pb *scryv1.ViewState) (workspace.ViewState, error) {
	if pb == nil || pb.View == nil {
		return nil, errors.New("view state must not be nil")
	}

	switch v := pb.View.(type) {
	case *scryv1.ViewState_Table:
		t := v.Table
		var gvr client.GVR
		if t.GetGvr() != "" {
			gvr = *client.NewGVR(t.GetGvr())
		}
		marked := make([]client.ResourceRef, 0, len(t.GetMarkedRefs()))
		for _, r := range t.GetMarkedRefs() {
			marked = append(marked, ResourceRefFromProto(r))
		}
		return workspace.TableView{
			GVR:         gvr,
			Namespace:   t.GetNamespace(),
			Filter:      t.GetFilter(),
			FaultsOnly:  t.GetFaultsOnly(),
			SortCol:     t.GetSortCol(),
			SortAsc:     t.GetSortAsc(),
			Wide:        t.GetWide(),
			Grouped:     t.GetGrouped(),
			SelectedRef: ResourceRefFromProto(t.GetSelectedRef()),
			MarkedRefs:  marked,
		}, nil
	case *scryv1.ViewState_Detail:
		kind, err := DetailKindFromProto(v.Detail.GetKind())
		if err != nil {
			return nil, err
		}
		var gvr client.GVR
		if v.Detail.GetGvr() != "" {
			gvr = *client.NewGVR(v.Detail.GetGvr())
		}
		return workspace.DetailView{
			Kind: kind,
			Ref:  ResourceRefFromProto(v.Detail.GetRef()),
			GVR:  gvr,
		}, nil
	case *scryv1.ViewState_Log:
		var gvr client.GVR
		if v.Log.GetGvr() != "" {
			gvr = *client.NewGVR(v.Log.GetGvr())
		}
		return workspace.LogView{
			Ref:         ResourceRefFromProto(v.Log.GetRef()),
			GVR:         gvr,
			Container:   v.Log.GetContainer(),
			Interleaved: v.Log.GetInterleaved(),
			Follow:      v.Log.GetFollow(),
			Filter:      v.Log.GetFilter(),
		}, nil
	case *scryv1.ViewState_Flow:
		return workspace.FlowView{Namespace: v.Flow.GetNamespace()}, nil
	case *scryv1.ViewState_Gpu:
		return workspace.GPUView{}, nil
	case *scryv1.ViewState_Drift:
		return workspace.DriftView{Namespace: v.Drift.GetNamespace()}, nil
	default:
		return nil, fmt.Errorf("unknown view state variant: %T", pb.View)
	}
}

// CapabilitySetToProto converts a workspace.CapabilitySet into protobuf.
func CapabilitySetToProto(cs workspace.CapabilitySet) *scryv1.CapabilitySet {
	out := &scryv1.CapabilitySet{}
	for _, entry := range capabilityMap {
		if cs.Has(entry.ws) {
			out.Allowed = append(out.Allowed, entry.pb)
		} else if reason := cs.DenyReason(entry.ws); reason != "" {
			out.Denied = append(out.Denied, &scryv1.DeniedCapability{
				Capability: entry.pb,
				Reason:     reason,
			})
		}
	}

	return out
}

// WorkspaceStateToProto converts a workspace.State and its CapabilitySet into protobuf.
func WorkspaceStateToProto(st *workspace.State, caps workspace.CapabilitySet) *scryv1.WorkspaceState {
	if st == nil {
		return nil
	}
	stack := make([]*scryv1.ViewState, 0, len(st.Stack))
	for _, v := range st.Stack {
		if pv := ViewStateToProto(v); pv != nil {
			stack = append(stack, pv)
		}
	}

	return &scryv1.WorkspaceState{
		Revision:      st.Revision,
		WorkspaceId:   st.WorkspaceID,
		Fleet:         FleetSelectionToProto(st.Fleet),
		Stack:         stack,
		ActiveAgentId: st.ActiveAgentID,
		Drawer:        DrawerStateToProto(st.Drawer),
		Capabilities:  CapabilitySetToProto(caps),
	}
}

// WorkspaceCommandFromProto converts a protobuf WorkspaceCommand into workspace.Command.
func WorkspaceCommandFromProto(pb *scryv1.WorkspaceCommand) (workspace.Command, error) {
	if pb == nil || pb.Command == nil {
		return nil, errors.New("workspace command must not be nil")
	}

	switch c := pb.Command.(type) {
	case *scryv1.WorkspaceCommand_PushView:
		v, err := ViewStateFromProto(c.PushView.GetView())
		if err != nil {
			return nil, err
		}
		return workspace.PushView{View: v}, nil
	case *scryv1.WorkspaceCommand_PopView:
		return workspace.PopView{}, nil
	case *scryv1.WorkspaceCommand_SetFilter:
		return workspace.SetFilter{Filter: c.SetFilter.GetFilter()}, nil
	case *scryv1.WorkspaceCommand_ClearFilter:
		return workspace.ClearFilter{}, nil
	case *scryv1.WorkspaceCommand_SetFaultsOnly:
		return workspace.SetFaultsOnly{Enabled: c.SetFaultsOnly.GetEnabled()}, nil
	case *scryv1.WorkspaceCommand_SetSort:
		return workspace.SetSort{Column: c.SetSort.GetColumn(), Asc: c.SetSort.GetAscending()}, nil
	case *scryv1.WorkspaceCommand_SetWide:
		return workspace.SetWide{Enabled: c.SetWide.GetEnabled()}, nil
	case *scryv1.WorkspaceCommand_SetGrouped:
		return workspace.SetGrouped{Enabled: c.SetGrouped.GetEnabled()}, nil
	case *scryv1.WorkspaceCommand_SetFleet:
		return workspace.SetFleet{Fleet: FleetSelectionFromProto(c.SetFleet.GetSelection())}, nil
	case *scryv1.WorkspaceCommand_SetNamespace:
		return workspace.SetNamespace{Namespace: c.SetNamespace.GetNamespace()}, nil
	case *scryv1.WorkspaceCommand_SelectRef:
		return workspace.SelectRef{Ref: ResourceRefFromProto(c.SelectRef.GetRef())}, nil
	case *scryv1.WorkspaceCommand_ToggleMark:
		return workspace.ToggleMark{Ref: ResourceRefFromProto(c.ToggleMark.GetRef())}, nil
	case *scryv1.WorkspaceCommand_ClearMarks:
		return workspace.ClearMarks{}, nil
	case *scryv1.WorkspaceCommand_OpenDetail:
		kind, err := DetailKindFromProto(c.OpenDetail.GetKind())
		if err != nil {
			return nil, err
		}
		return workspace.OpenDetail{
			Kind: kind,
			Ref:  ResourceRefFromProto(c.OpenDetail.GetRef()),
		}, nil
	case *scryv1.WorkspaceCommand_OpenLogs:
		return workspace.OpenLogs{
			Ref:         ResourceRefFromProto(c.OpenLogs.GetRef()),
			Container:   c.OpenLogs.GetContainer(),
			Interleaved: c.OpenLogs.GetInterleaved(),
			Follow:      c.OpenLogs.GetFollow(),
			Filter:      c.OpenLogs.GetFilter(),
		}, nil
	case *scryv1.WorkspaceCommand_SetDrawer:
		ds, err := DrawerStateFromProto(c.SetDrawer.GetDrawer())
		if err != nil {
			return nil, err
		}
		return workspace.SetDrawer{State: ds}, nil
	case *scryv1.WorkspaceCommand_SelectAgent:
		return workspace.SelectAgent{AgentID: c.SelectAgent.GetAgentId()}, nil
	default:
		return nil, fmt.Errorf("unknown workspace command variant: %T", pb.Command)
	}
}

// ClusterHealthToProto converts a fleet.Health into protobuf ClusterHealth.
func ClusterHealthToProto(h fleet.Health) scryv1.ClusterHealth {
	switch h {
	case fleet.Live:
		return scryv1.ClusterHealth_CLUSTER_HEALTH_LIVE
	case fleet.Stale:
		return scryv1.ClusterHealth_CLUSTER_HEALTH_STALE
	case fleet.Offline:
		return scryv1.ClusterHealth_CLUSTER_HEALTH_OFFLINE
	case fleet.Connecting, fleet.Syncing:
		return scryv1.ClusterHealth_CLUSTER_HEALTH_SYNCING
	default:
		return scryv1.ClusterHealth_CLUSTER_HEALTH_UNSPECIFIED
	}
}

// AgentModeToProto converts a sessionlog mode string into protobuf AgentMode.
func AgentModeToProto(mode string) scryv1.AgentMode {
	switch mode {
	case modeSafety:
		return scryv1.AgentMode_AGENT_MODE_SAFETY
	case modeAuto:
		return scryv1.AgentMode_AGENT_MODE_AUTO
	case modeDanger:
		return scryv1.AgentMode_AGENT_MODE_DANGER
	default:
		return scryv1.AgentMode_AGENT_MODE_UNSPECIFIED
	}
}

// AgentModeFromProto converts a protobuf AgentMode into a canonical mode string.
func AgentModeFromProto(mode scryv1.AgentMode) string {
	switch mode {
	case scryv1.AgentMode_AGENT_MODE_SAFETY:
		return modeSafety
	case scryv1.AgentMode_AGENT_MODE_AUTO:
		return modeAuto
	case scryv1.AgentMode_AGENT_MODE_DANGER:
		return modeDanger
	default:
		return ""
	}
}

// SessionStatusToProto converts a sessionlog status and closed flag into protobuf.
func SessionStatusToProto(st sessionlog.SessionStatus, closed bool) scryv1.SessionStatus {
	if closed {
		return scryv1.SessionStatus_SESSION_STATUS_CLOSED
	}
	switch st {
	case sessionlog.StatusIdle:
		return scryv1.SessionStatus_SESSION_STATUS_IDLE
	case sessionlog.StatusWorking:
		return scryv1.SessionStatus_SESSION_STATUS_RUNNING
	case sessionlog.StatusNeedsApproval:
		return scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL
	case sessionlog.StatusError:
		return scryv1.SessionStatus_SESSION_STATUS_ERROR
	default:
		return scryv1.SessionStatus_SESSION_STATUS_UNSPECIFIED
	}
}

// SessionStatusFromProto converts a protobuf SessionStatus into sessionlog.SessionStatus.
func SessionStatusFromProto(st scryv1.SessionStatus) sessionlog.SessionStatus {
	switch st {
	case scryv1.SessionStatus_SESSION_STATUS_IDLE, scryv1.SessionStatus_SESSION_STATUS_CLOSED:
		return sessionlog.StatusIdle
	case scryv1.SessionStatus_SESSION_STATUS_RUNNING:
		return sessionlog.StatusWorking
	case scryv1.SessionStatus_SESSION_STATUS_WAITING_APPROVAL:
		return sessionlog.StatusNeedsApproval
	case scryv1.SessionStatus_SESSION_STATUS_ERROR:
		return sessionlog.StatusError
	default:
		return sessionlog.StatusIdle
	}
}

// ApprovalDecisionToProto converts a sessionlog decision string into protobuf.
func ApprovalDecisionToProto(d string) scryv1.ApprovalDecision {
	switch d {
	case decisionDeny:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_DENY
	case decisionApproveOnce:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE
	case decisionApproveContext:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT
	default:
		return scryv1.ApprovalDecision_APPROVAL_DECISION_UNSPECIFIED
	}
}

// ApprovalDecisionFromProto converts a protobuf ApprovalDecision into its canonical string.
func ApprovalDecisionFromProto(d scryv1.ApprovalDecision) (string, error) {
	switch d {
	case scryv1.ApprovalDecision_APPROVAL_DECISION_DENY:
		return decisionDeny, nil
	case scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_ONCE:
		return decisionApproveOnce, nil
	case scryv1.ApprovalDecision_APPROVAL_DECISION_APPROVE_CONTEXT:
		return decisionApproveContext, nil
	default:
		return "", fmt.Errorf("unspecified or unknown approval decision: %v", d)
	}
}

// PendingApprovalToProto converts a sessionlog.PendingApproval into protobuf.
func PendingApprovalToProto(p *sessionlog.PendingApproval) *scryv1.PendingApproval {
	if p == nil {
		return nil
	}

	return &scryv1.PendingApproval{
		ApprovalId: p.ApprovalID,
		Summary:    p.Summary,
		Diff:       p.Diff,
		Clusters:   slices.Clone(p.Clusters),
		CanTrust:   p.CanTrust,
		Verb:       p.Verb,
		Object:     p.Object,
		Reason:     p.Reason,
	}
}

// SessionSnapshotToProto converts a sessionlog.SessionSnapshot into protobuf.
func SessionSnapshotToProto(snap *sessionlog.SessionSnapshot) *scryv1.SessionSnapshot {
	if snap == nil {
		return nil
	}
	out := &scryv1.SessionSnapshot{
		SessionId:       snap.ID,
		Title:           snap.Title,
		Summary:         snap.Summary,
		Status:          SessionStatusToProto(snap.Status, snap.Closed),
		Unread:          snap.Unread,
		Mode:            AgentModeToProto(snap.Mode),
		Model:           snap.Model,
		PromptCount:     uint32(max(snap.PromptCount, 0)),
		PendingApproval: PendingApprovalToProto(snap.PendingApproval),
		Closed:          snap.Closed,
		LastSeq:         snap.LastSeq,
		WritesEnabled:   snap.WritesEnabled,
		Provider:        snap.Provider,
		AutoApproved:    slices.Clone(snap.AutoApproved),
	}
	if !snap.CreatedAt.IsZero() {
		out.CreatedAt = timestamppb.New(snap.CreatedAt)
	}
	if !snap.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(snap.UpdatedAt)
	}

	return out
}

// WatchInfoToProto converts a watch.WatchInfo into protobuf.
func WatchInfoToProto(w *watch.WatchInfo) *scryv1.WatchInfo {
	if w == nil {
		return nil
	}
	out := &scryv1.WatchInfo{
		Id:        w.ID,
		SessionId: w.SessionID,
		Label:     w.Label,
		Kind:      string(w.Kind),
		Cluster:   w.Cluster,
		Namespace: w.Namespace,
		Resource:  w.Resource,
		Action:    string(w.OnFire),
	}
	if !w.CreatedAt.IsZero() {
		out.CreatedAt = timestamppb.New(w.CreatedAt)
	}
	if !w.ExpiresAt.IsZero() {
		out.ExpiresAt = timestamppb.New(w.ExpiresAt)
	}

	return out
}

// TranscriptEventToProto converts a durable sessionlog.Event into protobuf.
func TranscriptEventToProto(ev *sessionlog.Event) (*scryv1.TranscriptEvent, error) {
	if ev == nil {
		return nil, errors.New("event must not be nil")
	}
	out := &scryv1.TranscriptEvent{
		Seq:       ev.Seq,
		SessionId: ev.SessionID,
	}
	if !ev.Time.IsZero() {
		out.Timestamp = timestamppb.New(ev.Time)
	}

	if err := populateTranscriptOneof(ev, out); err != nil {
		return nil, err
	}

	return out, nil
}

//nolint:funlen // A flat switch, one case per kind: splitting it would only scatter the mapping.
func populateTranscriptOneof(ev *sessionlog.Event, out *scryv1.TranscriptEvent) error {
	switch ev.Kind {
	case sessionlog.EventSessionCreated:
		var p sessionlog.SessionCreatedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_SessionCreated{
			SessionCreated: &scryv1.SessionCreatedEvent{
				Title: p.Title,
				Mode:  AgentModeToProto(p.Mode),
				Model: p.Model,
			},
		}
	case sessionlog.EventSessionClosed:
		var p sessionlog.SessionClosedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_SessionClosed{
			SessionClosed: &scryv1.SessionClosedEvent{Reason: p.Reason},
		}
	case sessionlog.EventUserPrompt:
		var p sessionlog.UserPromptPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_UserPrompt{
			UserPrompt: &scryv1.UserPromptEvent{
				Text:    p.Text,
				IsEvent: p.IsEvent,
			},
		}
	case sessionlog.EventAssistantDelta:
		var p sessionlog.AssistantDeltaPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_AssistantDelta{
			AssistantDelta: &scryv1.AssistantDeltaEvent{Text: p.Text},
		}
	case sessionlog.EventAssistantDone:
		var p sessionlog.AssistantDonePayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_AssistantDone{
			AssistantDone: &scryv1.AssistantDoneEvent{Text: p.Text, StopReason: p.StopReason},
		}
	case sessionlog.EventToolCall:
		var p sessionlog.ToolCallPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ToolCall{
			ToolCall: &scryv1.ToolCallEvent{
				CallId:        p.CallID,
				Name:          p.Name,
				ArgumentsJson: string(p.Input),
			},
		}
	case sessionlog.EventToolResult:
		var p sessionlog.ToolResultPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ToolResult{
			ToolResult: &scryv1.ToolResultEvent{
				CallId:  p.CallID,
				Name:    p.Name,
				Output:  p.Output,
				IsError: p.IsError,
			},
		}
	case sessionlog.EventApprovalRequested:
		var p sessionlog.ApprovalRequestedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ApprovalRequested{
			ApprovalRequested: &scryv1.ApprovalRequestedEvent{
				Approval: &scryv1.PendingApproval{
					ApprovalId: p.ApprovalID,
					Summary:    p.Summary,
					Diff:       p.Diff,
					Clusters:   slices.Clone(p.Clusters),
					CanTrust:   p.CanTrust,
					Verb:       p.Verb,
					Object:     p.Object,
					Reason:     p.Reason,
				},
				Verb:   p.Verb,
				Object: p.Object,
				Reason: p.Reason,
			},
		}
	case sessionlog.EventApprovalResolved:
		var p sessionlog.ApprovalResolvedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ApprovalResolved{
			ApprovalResolved: &scryv1.ApprovalResolvedEvent{
				ApprovalId: p.ApprovalID,
				Decision:   ApprovalDecisionToProto(p.Decision),
			},
		}
	case sessionlog.EventStatusChanged:
		var p sessionlog.StatusChangedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_StatusChanged{
			StatusChanged: &scryv1.StatusChangedEvent{
				Status: SessionStatusToProto(p.Status, false),
				Unread: p.Unread,
			},
		}
	case sessionlog.EventSummaryUpdated:
		var p sessionlog.SummaryUpdatedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_SummaryUpdated{
			SummaryUpdated: &scryv1.SummaryUpdatedEvent{
				Summary:   p.Summary,
				PromptGen: uint32(p.PromptGen),
			},
		}
	case sessionlog.EventModeChanged:
		var p sessionlog.ModeChangedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ModeChanged{
			ModeChanged: &scryv1.ModeChangedEvent{Mode: AgentModeToProto(p.Mode)},
		}
	case sessionlog.EventModelChanged:
		var p sessionlog.ModelChangedPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_ModelChanged{
			ModelChanged: &scryv1.ModelChangedEvent{Model: p.Model},
		}
	case sessionlog.EventNotice:
		var p sessionlog.NoticePayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_Notice{
			Notice: &scryv1.NoticeEvent{
				Level: p.Level,
				Text:  p.Text,
			},
		}
	case sessionlog.EventError:
		var p sessionlog.ErrorPayload
		if err := ev.UnmarshalPayload(&p); err != nil {
			return err
		}
		out.Event = &scryv1.TranscriptEvent_Error{
			Error: &scryv1.ErrorEvent{Message: p.Message, Code: p.Kind},
		}
	default:
		return fmt.Errorf("unknown sessionlog event kind: %q", ev.Kind)
	}

	return nil
}

// TranscriptEventFromProto extracts the sessionlog EventKind and typed payload
// from a protobuf TranscriptEvent sent by an attached runner.
func TranscriptEventFromProto(pb *scryv1.TranscriptEvent) (sessionlog.EventKind, any, error) {
	if pb == nil || pb.Event == nil {
		return "", nil, errors.New("transcript event must not be nil")
	}

	switch e := pb.Event.(type) {
	case *scryv1.TranscriptEvent_SessionCreated:
		return sessionlog.EventSessionCreated, sessionlog.SessionCreatedPayload{
			Title: e.SessionCreated.GetTitle(),
			Mode:  AgentModeFromProto(e.SessionCreated.GetMode()),
			Model: e.SessionCreated.GetModel(),
		}, nil
	case *scryv1.TranscriptEvent_SessionClosed:
		return sessionlog.EventSessionClosed, sessionlog.SessionClosedPayload{
			Reason: e.SessionClosed.GetReason(),
		}, nil
	case *scryv1.TranscriptEvent_UserPrompt:
		return sessionlog.EventUserPrompt, sessionlog.UserPromptPayload{
			Text:    e.UserPrompt.GetText(),
			IsEvent: e.UserPrompt.GetIsEvent(),
		}, nil
	case *scryv1.TranscriptEvent_AssistantDelta:
		return sessionlog.EventAssistantDelta, sessionlog.AssistantDeltaPayload{
			Text: e.AssistantDelta.GetText(),
		}, nil
	case *scryv1.TranscriptEvent_AssistantDone:
		return sessionlog.EventAssistantDone, sessionlog.AssistantDonePayload{
			Text:       e.AssistantDone.GetText(),
			StopReason: e.AssistantDone.GetStopReason(),
		}, nil
	case *scryv1.TranscriptEvent_ToolCall:
		var raw json.RawMessage
		if s := e.ToolCall.GetArgumentsJson(); s != "" {
			if json.Valid([]byte(s)) {
				raw = json.RawMessage(s)
			} else {
				encoded, err := json.Marshal(s)
				if err != nil {
					return "", nil, err
				}
				raw = encoded
			}
		}
		return sessionlog.EventToolCall, sessionlog.ToolCallPayload{
			CallID: e.ToolCall.GetCallId(),
			Name:   e.ToolCall.GetName(),
			Input:  raw,
		}, nil
	case *scryv1.TranscriptEvent_ToolResult:
		return sessionlog.EventToolResult, sessionlog.ToolResultPayload{
			CallID:  e.ToolResult.GetCallId(),
			Name:    e.ToolResult.GetName(),
			Output:  e.ToolResult.GetOutput(),
			IsError: e.ToolResult.GetIsError(),
		}, nil
	case *scryv1.TranscriptEvent_ApprovalRequested:
		ap := e.ApprovalRequested.GetApproval()
		if ap == nil {
			return "", nil, errors.New("approval_requested event missing approval payload")
		}
		verb := ap.GetVerb()
		if verb == "" {
			verb = e.ApprovalRequested.GetVerb()
		}
		obj := ap.GetObject()
		if obj == "" {
			obj = e.ApprovalRequested.GetObject()
		}
		reason := ap.GetReason()
		if reason == "" {
			reason = e.ApprovalRequested.GetReason()
		}
		return sessionlog.EventApprovalRequested, sessionlog.ApprovalRequestedPayload{
			ApprovalID: ap.GetApprovalId(),
			Summary:    ap.GetSummary(),
			Diff:       ap.GetDiff(),
			Clusters:   slices.Clone(ap.GetClusters()),
			CanTrust:   ap.GetCanTrust(),
			Verb:       verb,
			Object:     obj,
			Reason:     reason,
		}, nil
	case *scryv1.TranscriptEvent_ApprovalResolved:
		dec, err := ApprovalDecisionFromProto(e.ApprovalResolved.GetDecision())
		if err != nil {
			return "", nil, err
		}
		return sessionlog.EventApprovalResolved, sessionlog.ApprovalResolvedPayload{
			ApprovalID: e.ApprovalResolved.GetApprovalId(),
			Decision:   dec,
		}, nil
	case *scryv1.TranscriptEvent_StatusChanged:
		return sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{
			Status: SessionStatusFromProto(e.StatusChanged.GetStatus()),
			Unread: e.StatusChanged.GetUnread(),
		}, nil
	case *scryv1.TranscriptEvent_SummaryUpdated:
		return sessionlog.EventSummaryUpdated, sessionlog.SummaryUpdatedPayload{
			Summary:   e.SummaryUpdated.GetSummary(),
			PromptGen: uint64(e.SummaryUpdated.GetPromptGen()),
		}, nil
	case *scryv1.TranscriptEvent_ModeChanged:
		return sessionlog.EventModeChanged, sessionlog.ModeChangedPayload{
			Mode: AgentModeFromProto(e.ModeChanged.GetMode()),
		}, nil
	case *scryv1.TranscriptEvent_ModelChanged:
		return sessionlog.EventModelChanged, sessionlog.ModelChangedPayload{
			Model: e.ModelChanged.GetModel(),
		}, nil
	case *scryv1.TranscriptEvent_Notice:
		return sessionlog.EventNotice, sessionlog.NoticePayload{
			Level: e.Notice.GetLevel(),
			Text:  e.Notice.GetText(),
		}, nil
	case *scryv1.TranscriptEvent_Error:
		return sessionlog.EventError, sessionlog.ErrorPayload{
			Message: e.Error.GetMessage(),
			Kind:    e.Error.GetCode(),
		}, nil
	default:
		return "", nil, fmt.Errorf("unknown transcript event variant: %T", pb.Event)
	}
}
