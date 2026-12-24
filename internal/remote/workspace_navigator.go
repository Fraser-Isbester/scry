// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package remote

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/workspace"
)

const defaultWorkspaceID = "default"

var _ agent.Navigator = (*WorkspaceNavigator)(nil)

// allCapabilities lists every workspace.Capability in deterministic sorted
// order for formatting denied capabilities and reasons.
var allCapabilities = []workspace.Capability{
	workspace.CapClearFilter,
	workspace.CapClearMarks,
	workspace.CapFaultsOnly,
	workspace.CapFilter,
	workspace.CapGrouped,
	workspace.CapMark,
	workspace.CapMutateSelected,
	workspace.CapOpenDetail,
	workspace.CapOpenLogs,
	workspace.CapPopView,
	workspace.CapPushView,
	workspace.CapSelectAgent,
	workspace.CapSelectRef,
	workspace.CapSetDrawer,
	workspace.CapSetFleet,
	workspace.CapSetNamespace,
	workspace.CapSort,
	workspace.CapWide,
}

// WorkspaceNavigator implements agent.Navigator by translating *agent.NavTarget
// into typed scryv1.WorkspaceCommand messages and dispatching them via
// WorkspaceService.Dispatch.
type WorkspaceNavigator struct {
	ws          scryv1.WorkspaceServiceClient
	workspaceID string

	mu        sync.RWMutex
	lastState *scryv1.WorkspaceState
}

// NewWorkspaceNavigator constructs a WorkspaceNavigator targeting workspaceID
// (defaulting to "default" when empty).
func NewWorkspaceNavigator(ws scryv1.WorkspaceServiceClient, workspaceID string) *WorkspaceNavigator {
	id := strings.TrimSpace(workspaceID)
	if id == "" {
		id = defaultWorkspaceID
	}
	return &WorkspaceNavigator{
		ws:          ws,
		workspaceID: id,
	}
}

// UpdateState caches the most recent WorkspaceState snapshot observed from the
// server (for example, from WatchWorkspace or a prior Dispatch).
func (n *WorkspaceNavigator) UpdateState(st *scryv1.WorkspaceState) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.lastState = st
	n.mu.Unlock()
}

// LastState returns the most recently cached proto WorkspaceState, or nil if
// none has been observed yet.
func (n *WorkspaceNavigator) LastState() *scryv1.WorkspaceState {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.lastState
}

// WorkspaceContext returns a formatted summary of the last observed workspace
// ViewState and its legal Capabilities for the <scry> prompt block.
func (n *WorkspaceNavigator) WorkspaceContext(_ context.Context) string {
	return FormatProtoWorkspaceContext(n.LastState())
}

// Navigate implements agent.Navigator by translating target into typed
// WorkspaceCommand RPCs and dispatching them sequentially.
func (n *WorkspaceNavigator) Navigate(ctx context.Context, target *agent.NavTarget) error {
	if n == nil || n.ws == nil {
		return errors.New("workspace navigator: client is nil")
	}

	cur := WorkspaceStateFromProto(n.LastState())
	cmds, err := TranslateNavTarget(target, cur)
	if err != nil {
		return err
	}

	for _, cmd := range cmds {
		pbCmd, err := CommandToProto(cmd)
		if err != nil {
			return fmt.Errorf("workspace navigator: encode %s: %w", cmd.CommandName(), err)
		}
		resp, err := n.ws.Dispatch(ctx, &scryv1.DispatchRequest{
			WorkspaceId: n.workspaceID,
			Command:     pbCmd,
		})
		if err != nil {
			return fmt.Errorf("workspace navigator: dispatch %s: %w", cmd.CommandName(), err)
		}
		if resp != nil && resp.GetState() != nil {
			n.UpdateState(resp.GetState())
		}
	}

	return nil
}

// TranslateNavTarget converts a high-level agent.NavTarget into the ordered
// sequence of typed workspace.Command inputs for the Workspace FSM.
//
//nolint:gocritic // current is a value snapshot matching workspace.Reduce.
func TranslateNavTarget(target *agent.NavTarget, current workspace.State) ([]workspace.Command, error) {
	if target == nil {
		return nil, errors.New("navigate_view: target is required")
	}
	if !navHasAction(target) {
		return nil, errors.New("navigate_view: at least one action is required")
	}

	var cmds []workspace.Command

	if target.Back {
		cmds = append(cmds, workspace.PopView{})
	}

	clusterRaw := strings.TrimSpace(target.Cluster)
	var singleCluster string
	if clusterRaw != "" {
		sel, err := parseFleetExpr(clusterRaw, current.Fleet)
		if err != nil {
			return nil, fmt.Errorf("navigate_view: %w", err)
		}
		cmds = append(cmds, workspace.SetFleet{Fleet: sel})
		if len(sel.Contexts) == 1 {
			singleCluster = sel.Contexts[0]
		}
	}

	viewName := strings.TrimSpace(target.View)
	nsRaw := strings.TrimSpace(target.Namespace)
	flt := strings.TrimPrefix(strings.TrimSpace(target.Filter), "/")
	sortCol := strings.TrimSpace(target.SortColumn)
	sortAsc := true
	if target.SortAsc != nil {
		sortAsc = *target.SortAsc
	}

	if viewName != "" {
		viewCmds, err := translateNavView(target, current, viewName, nsRaw, flt, sortCol, sortAsc, singleCluster)
		if err != nil {
			return nil, err
		}
		cmds = append(cmds, viewCmds...)
		return cmds, nil
	}

	// No view transition requested: apply in-place commands on the current view.
	if nsRaw != "" {
		cmds = append(cmds, workspace.SetNamespace{Namespace: workspace.NormalizeNamespace(nsRaw)})
	}
	if target.ClearFilter {
		cmds = append(cmds, workspace.ClearFilter{})
	} else if flt != "" {
		cmds = append(cmds, workspace.SetFilter{Filter: flt})
	}
	if target.FaultsOnly != nil {
		cmds = append(cmds, workspace.SetFaultsOnly{Enabled: *target.FaultsOnly})
	}
	if sortCol != "" {
		cmds = append(cmds, workspace.SetSort{Column: sortCol, Asc: sortAsc})
	}
	if target.Wide != nil {
		cmds = append(cmds, workspace.SetWide{Enabled: *target.Wide})
	}
	if target.Grouped != nil {
		cmds = append(cmds, workspace.SetGrouped{Enabled: *target.Grouped})
	}

	return cmds, nil
}

func navHasAction(t *agent.NavTarget) bool {
	return strings.TrimSpace(t.View) != "" ||
		strings.TrimSpace(t.Cluster) != "" ||
		strings.TrimSpace(t.Namespace) != "" ||
		strings.TrimSpace(t.Filter) != "" ||
		t.ClearFilter ||
		t.FaultsOnly != nil ||
		strings.TrimSpace(t.SortColumn) != "" ||
		t.Wide != nil ||
		t.Grouped != nil ||
		t.Back
}

//nolint:gocritic // current is a value snapshot matching workspace.Reduce.
func translateNavView(
	target *agent.NavTarget,
	current workspace.State,
	viewName, nsRaw, flt, sortCol string,
	sortAsc bool,
	singleCluster string,
) ([]workspace.Command, error) {
	lower := strings.ToLower(viewName)
	defaultNS := activeNamespace(current)
	resource := strings.TrimSpace(target.Resource)

	switch lower {
	case "logs", "log":
		var cmds []workspace.Command
		if resource != "" {
			gvr, ref, isWorkload, err := parseNavResource(resource, nsRaw, defaultNS, singleCluster)
			if err != nil {
				return nil, fmt.Errorf("navigate_view logs: %w", err)
			}
			lv := workspace.LogView{
				Ref:         ref,
				GVR:         *gvr,
				Interleaved: isWorkload,
				Follow:      true,
			}
			if !target.ClearFilter && flt != "" {
				lv.Filter = flt
			}
			cmds = append(cmds, workspace.PushView{View: lv})
		} else {
			openCmd := workspace.OpenLogs{Follow: true}
			if !target.ClearFilter && flt != "" {
				openCmd.Filter = flt
			}
			cmds = append(cmds, openCmd)
			if target.ClearFilter {
				cmds = append(cmds, workspace.ClearFilter{})
			}
		}
		cmds = append(cmds, appendTableOnlyOptions(target, sortCol, sortAsc)...)
		return cmds, nil

	case "describe", "yaml":
		kind := workspace.DetailDescribe
		if lower == "yaml" {
			kind = workspace.DetailYAML
		}
		return translateDetailView(kind, lower, target, resource, nsRaw, defaultNS, singleCluster, flt, sortCol, sortAsc)

	case "events":
		if resource != "" {
			return translateDetailView(workspace.DetailEvents, "events", target, resource, nsRaw, defaultNS, singleCluster, flt, sortCol, sortAsc)
		}
		// Without a target resource, "events" opens the events table view.

	case "flow":
		ns := effectiveNamespace(nsRaw, defaultNS)
		cmds := []workspace.Command{workspace.PushView{View: workspace.FlowView{Namespace: ns}}}
		cmds = append(cmds, appendFilterOptions(target, flt)...)
		cmds = append(cmds, appendTableOnlyOptions(target, sortCol, sortAsc)...)
		return cmds, nil

	case "gpu":
		cmds := []workspace.Command{workspace.PushView{View: workspace.GPUView{}}}
		cmds = append(cmds, appendFilterOptions(target, flt)...)
		cmds = append(cmds, appendTableOnlyOptions(target, sortCol, sortAsc)...)
		return cmds, nil

	case "drift":
		ns := effectiveNamespace(nsRaw, defaultNS)
		cmds := []workspace.Command{workspace.PushView{View: workspace.DriftView{Namespace: ns}}}
		cmds = append(cmds, appendFilterOptions(target, flt)...)
		cmds = append(cmds, appendTableOnlyOptions(target, sortCol, sortAsc)...)
		return cmds, nil
	}

	gvr := resolveTableGVR(lower, viewName)
	ns := effectiveNamespace(nsRaw, defaultNS)
	if isClusterScopedGVR(gvr) {
		ns = client.NamespaceAll
	}
	tv := workspace.TableView{
		GVR:       *gvr,
		Namespace: ns,
	}
	if !target.ClearFilter && flt != "" {
		tv.Filter = flt
	}
	if target.FaultsOnly != nil {
		tv.FaultsOnly = *target.FaultsOnly
	}
	if sortCol != "" {
		tv.SortCol = sortCol
		tv.SortAsc = sortAsc
	}
	if target.Wide != nil {
		tv.Wide = *target.Wide
	}
	if target.Grouped != nil {
		tv.Grouped = *target.Grouped
	}
	return []workspace.Command{workspace.PushView{View: tv}}, nil
}

func translateDetailView(
	kind workspace.DetailKind,
	label string,
	target *agent.NavTarget,
	resource, nsRaw, defaultNS, singleCluster, flt, sortCol string,
	sortAsc bool,
) ([]workspace.Command, error) {
	var cmds []workspace.Command
	if resource != "" {
		gvr, ref, _, err := parseNavResource(resource, nsRaw, defaultNS, singleCluster)
		if err != nil {
			return nil, fmt.Errorf("navigate_view %s: %w", label, err)
		}
		cmds = append(cmds, workspace.PushView{View: workspace.DetailView{Kind: kind, Ref: ref, GVR: *gvr}})
	} else {
		cmds = append(cmds, workspace.OpenDetail{Kind: kind})
	}
	cmds = append(cmds, appendFilterOptions(target, flt)...)
	cmds = append(cmds, appendTableOnlyOptions(target, sortCol, sortAsc)...)
	return cmds, nil
}

func appendFilterOptions(target *agent.NavTarget, flt string) []workspace.Command {
	if target.ClearFilter {
		return []workspace.Command{workspace.ClearFilter{}}
	}
	if flt != "" {
		return []workspace.Command{workspace.SetFilter{Filter: flt}}
	}
	return nil
}

func appendTableOnlyOptions(target *agent.NavTarget, sortCol string, sortAsc bool) []workspace.Command {
	var cmds []workspace.Command
	if target.FaultsOnly != nil {
		cmds = append(cmds, workspace.SetFaultsOnly{Enabled: *target.FaultsOnly})
	}
	if sortCol != "" {
		cmds = append(cmds, workspace.SetSort{Column: sortCol, Asc: sortAsc})
	}
	if target.Wide != nil {
		cmds = append(cmds, workspace.SetWide{Enabled: *target.Wide})
	}
	if target.Grouped != nil {
		cmds = append(cmds, workspace.SetGrouped{Enabled: *target.Grouped})
	}
	return cmds
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func activeNamespace(st workspace.State) string {
	switch v := st.Top().(type) {
	case workspace.TableView:
		return v.Namespace
	case workspace.FlowView:
		return v.Namespace
	case workspace.DriftView:
		return v.Namespace
	default:
		return ""
	}
}

func effectiveNamespace(nsRaw, fallback string) string {
	if nsRaw != "" {
		return workspace.NormalizeNamespace(nsRaw)
	}
	if fallback != "" {
		return workspace.NormalizeNamespace(fallback)
	}
	return client.NamespaceAll
}

// parseFleetExpr parses a cluster or fleet expression (e.g. "prod", "@a,b",
// "+dev", "-dev") against current into a workspace.FleetSelection.
func parseFleetExpr(raw string, current workspace.FleetSelection) (workspace.FleetSelection, error) {
	expr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if expr == "" {
		return workspace.FleetSelection{}, errors.New("cluster expression must not be empty")
	}

	parts := strings.Split(expr, ",")
	tokens := make([]string, 0, len(parts))
	incremental := true
	for _, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		if !strings.HasPrefix(tok, "+") && !strings.HasPrefix(tok, "-") {
			incremental = false
		}
		tokens = append(tokens, tok)
	}
	if len(tokens) == 0 {
		return workspace.FleetSelection{}, errors.New("cluster expression must not be empty")
	}

	if incremental {
		contexts := slices.Clone(current.Contexts)
		primary := current.Primary
		for _, tok := range tokens {
			op := tok[0]
			name := strings.TrimSpace(tok[1:])
			if name == "" {
				return workspace.FleetSelection{}, fmt.Errorf("invalid fleet modifier %q", tok)
			}
			switch op {
			case '+':
				if !slices.Contains(contexts, name) {
					contexts = append(contexts, name)
				}
				if primary == "" {
					primary = name
				}
			case '-':
				if i := slices.Index(contexts, name); i >= 0 {
					contexts = slices.Delete(contexts, i, i+1)
				}
				if primary == name {
					primary = ""
				}
			}
		}
		if len(contexts) == 0 {
			return workspace.FleetSelection{}, errors.New("fleet selection cannot be empty after removing contexts")
		}
		if primary == "" || !slices.Contains(contexts, primary) {
			primary = contexts[0]
		}
		return workspace.FleetSelection{
			Contexts: contexts,
			Primary:  primary,
		}, nil
	}

	contexts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		name := strings.TrimSpace(strings.TrimPrefix(tok, "@"))
		if name == "" {
			return workspace.FleetSelection{}, fmt.Errorf("blank cluster name in %q", raw)
		}
		if !slices.Contains(contexts, name) {
			contexts = append(contexts, name)
		}
	}
	return workspace.FleetSelection{
		Contexts: contexts,
		Primary:  contexts[0],
	}, nil
}

// parseNavResource parses a resource reference in one of four forms:
//   - kind/namespace/name (e.g. "deployment/prod/api")
//   - kind/name           (e.g. "deployment/api", using namespace arg or active ns)
//   - namespace/name      (e.g. "prod/api-0", defaulting to pod)
//   - name                (e.g. "api-0", defaulting to pod + namespace arg or active ns)
func parseNavResource(resource, namespace, defaultNS, cluster string) (*client.GVR, client.ResourceRef, bool, error) {
	resource = strings.TrimSpace(resource)
	if resource == "" {
		return nil, client.ResourceRef{}, false, errors.New("resource is required (e.g. deployment/<name> or pod/<name>)")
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
		if resolved, ok := resolveKnownGVR(p0); ok {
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
		resolved, ok := resolveKnownGVR(p0)
		if !ok {
			return nil, client.ResourceRef{}, false, fmt.Errorf("unknown resource kind %q", p0)
		}
		gvr = resolved
		ns = strings.TrimSpace(parts[1])
		name = strings.TrimSpace(parts[2])
	default:
		return nil, client.ResourceRef{}, false, fmt.Errorf("invalid resource reference %q", resource)
	}

	if name == "" {
		return nil, client.ResourceRef{}, false, fmt.Errorf("invalid resource reference %q: name is empty", resource)
	}

	ref := client.ResourceRef{
		Cluster: cluster,
		Name:    name,
	}
	if !isClusterScopedGVR(gvr) {
		resolvedNS := strings.TrimSpace(ns)
		if resolvedNS != "" {
			resolvedNS = workspace.NormalizeNamespace(resolvedNS)
		}
		if resolvedNS == "" || resolvedNS == client.NamespaceAll {
			if fallback := workspace.NormalizeNamespace(defaultNS); fallback != "" && fallback != client.NamespaceAll {
				resolvedNS = fallback
			}
		}
		if resolvedNS == "" || resolvedNS == client.NamespaceAll {
			resolvedNS = client.DefaultNamespace
		}
		ref.Namespace = resolvedNS
	}

	return gvr, ref, isWorkloadGVR(gvr), nil
}

func resolveTableGVR(lower, raw string) *client.GVR {
	if gvr, ok := resolveKnownGVR(lower); ok {
		return gvr
	}
	return client.NewGVR(raw)
}

//nolint:funlen // A flat switch, one case per kind: splitting it would only scatter the mapping.
func resolveKnownGVR(kind string) (*client.GVR, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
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
	case "watches", "watch":
		return client.WatchGVR, true
	case "perms", "perm":
		return client.PermGVR, true
	case "agents", "agent":
		return client.AgentGVR, true
	default:
		return nil, false
	}
}

func isClusterScopedGVR(gvr *client.GVR) bool {
	switch gvr {
	case client.NodeGVR, client.NsGVR, client.PvGVR, client.ScGVR,
		client.CrGVR, client.CrbGVR, client.CrdGVR, client.PcGVR:
		return true
	default:
		return false
	}
}

func isWorkloadGVR(gvr *client.GVR) bool {
	switch gvr {
	case client.DpGVR, client.StsGVR, client.DsGVR, client.RsGVR,
		client.JobGVR, client.CjGVR, client.SvcGVR:
		return true
	default:
		return false
	}
}

// CommandToProto encodes a domain workspace.Command as a scryv1.WorkspaceCommand.
func CommandToProto(cmd workspace.Command) (*scryv1.WorkspaceCommand, error) {
	if cmd == nil {
		return nil, errors.New("nil workspace command")
	}
	switch c := cmd.(type) {
	case workspace.PushView:
		v, err := ViewStateToProto(c.View)
		if err != nil {
			return nil, err
		}
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_PushView{
				PushView: &scryv1.PushViewCommand{View: v},
			},
		}, nil
	case workspace.PopView:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_PopView{
				PopView: &scryv1.PopViewCommand{},
			},
		}, nil
	case workspace.SetFilter:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFilter{
				SetFilter: &scryv1.SetFilterCommand{Filter: c.Filter},
			},
		}, nil
	case workspace.ClearFilter:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_ClearFilter{
				ClearFilter: &scryv1.ClearFilterCommand{},
			},
		}, nil
	case workspace.SetFaultsOnly:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFaultsOnly{
				SetFaultsOnly: &scryv1.SetFaultsOnlyCommand{Enabled: c.Enabled},
			},
		}, nil
	case workspace.SetSort:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetSort{
				SetSort: &scryv1.SetSortCommand{Column: c.Column, Ascending: c.Asc},
			},
		}, nil
	case workspace.SetWide:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetWide{
				SetWide: &scryv1.SetWideCommand{Enabled: c.Enabled},
			},
		}, nil
	case workspace.SetGrouped:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetGrouped{
				SetGrouped: &scryv1.SetGroupedCommand{Enabled: c.Enabled},
			},
		}, nil
	case workspace.SetFleet:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetFleet{
				SetFleet: &scryv1.SetFleetCommand{
					Selection: &scryv1.FleetSelection{
						Contexts: slices.Clone(c.Fleet.Contexts),
						Primary:  c.Fleet.Primary,
					},
				},
			},
		}, nil
	case workspace.SetNamespace:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetNamespace{
				SetNamespace: &scryv1.SetNamespaceCommand{Namespace: c.Namespace},
			},
		}, nil
	case workspace.SelectRef:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SelectRef{
				SelectRef: &scryv1.SelectRefCommand{Ref: resourceRefToProto(c.Ref)},
			},
		}, nil
	case workspace.ToggleMark:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_ToggleMark{
				ToggleMark: &scryv1.ToggleMarkCommand{Ref: resourceRefToProto(c.Ref)},
			},
		}, nil
	case workspace.ClearMarks:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_ClearMarks{
				ClearMarks: &scryv1.ClearMarksCommand{},
			},
		}, nil
	case workspace.OpenDetail:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_OpenDetail{
				OpenDetail: &scryv1.OpenDetailCommand{
					Kind: detailKindToProto(c.Kind),
					Ref:  resourceRefToProto(c.Ref),
				},
			},
		}, nil
	case workspace.OpenLogs:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_OpenLogs{
				OpenLogs: &scryv1.OpenLogsCommand{
					Ref:         resourceRefToProto(c.Ref),
					Container:   c.Container,
					Interleaved: c.Interleaved,
					Follow:      c.Follow,
					Filter:      c.Filter,
				},
			},
		}, nil
	case workspace.SetDrawer:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SetDrawer{
				SetDrawer: &scryv1.SetDrawerCommand{Drawer: drawerStateToProto(c.State)},
			},
		}, nil
	case workspace.SelectAgent:
		return &scryv1.WorkspaceCommand{
			Command: &scryv1.WorkspaceCommand_SelectAgent{
				SelectAgent: &scryv1.SelectAgentCommand{AgentId: c.AgentID},
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported workspace command %T", cmd)
	}
}

// ViewStateToProto encodes a domain workspace.ViewState as a scryv1.ViewState.
func ViewStateToProto(view workspace.ViewState) (*scryv1.ViewState, error) {
	if view == nil {
		return nil, errors.New("nil view state")
	}
	switch v := view.(type) {
	case workspace.TableView:
		marked := make([]*scryv1.ResourceRef, 0, len(v.MarkedRefs))
		for _, m := range v.MarkedRefs {
			marked = append(marked, resourceRefToProto(m))
		}
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Table{
				Table: &scryv1.TableViewState{
					Gvr:         v.GVR.String(),
					Namespace:   v.Namespace,
					Filter:      v.Filter,
					FaultsOnly:  v.FaultsOnly,
					SortCol:     v.SortCol,
					SortAsc:     v.SortAsc,
					Wide:        v.Wide,
					Grouped:     v.Grouped,
					SelectedRef: resourceRefToProto(v.SelectedRef),
					MarkedRefs:  marked,
				},
			},
		}, nil
	case workspace.DetailView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Detail{
				Detail: &scryv1.DetailViewState{
					Kind: detailKindToProto(v.Kind),
					Ref:  resourceRefToProto(v.Ref),
					Gvr:  v.GVR.String(),
				},
			},
		}, nil
	case workspace.LogView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Log{
				Log: &scryv1.LogViewState{
					Ref:         resourceRefToProto(v.Ref),
					Gvr:         v.GVR.String(),
					Container:   v.Container,
					Interleaved: v.Interleaved,
					Follow:      v.Follow,
					Filter:      v.Filter,
				},
			},
		}, nil
	case workspace.FlowView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Flow{
				Flow: &scryv1.FlowViewState{Namespace: v.Namespace},
			},
		}, nil
	case workspace.GPUView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Gpu{
				Gpu: &scryv1.GpuViewState{},
			},
		}, nil
	case workspace.DriftView:
		return &scryv1.ViewState{
			View: &scryv1.ViewState_Drift{
				Drift: &scryv1.DriftViewState{Namespace: v.Namespace},
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported view state %T", view)
	}
}

// WorkspaceStateFromProto converts a proto WorkspaceState into a domain
// workspace.State. A nil input returns the zero workspace.State.
func WorkspaceStateFromProto(st *scryv1.WorkspaceState) workspace.State {
	if st == nil {
		return workspace.State{}
	}
	out := workspace.State{
		Revision:      st.GetRevision(),
		WorkspaceID:   st.GetWorkspaceId(),
		ActiveAgentID: st.GetActiveAgentId(),
		Drawer:        drawerStateFromProto(st.GetDrawer()),
	}
	if fl := st.GetFleet(); fl != nil {
		out.Fleet = workspace.FleetSelection{
			Contexts: slices.Clone(fl.GetContexts()),
			Primary:  fl.GetPrimary(),
		}
	}
	if stack := st.GetStack(); len(stack) > 0 {
		out.Stack = make([]workspace.ViewState, 0, len(stack))
		for _, pv := range stack {
			if v := viewStateFromProto(pv); v != nil {
				out.Stack = append(out.Stack, v)
			}
		}
	}
	return out
}

func viewStateFromProto(pv *scryv1.ViewState) workspace.ViewState {
	if pv == nil {
		return nil
	}
	switch v := pv.GetView().(type) {
	case *scryv1.ViewState_Table:
		t := v.Table
		marked := make([]client.ResourceRef, 0, len(t.GetMarkedRefs()))
		for _, m := range t.GetMarkedRefs() {
			marked = append(marked, resourceRefFromProto(m))
		}
		var gvr client.GVR
		if raw := t.GetGvr(); raw != "" {
			gvr = *client.NewGVR(raw)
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
			SelectedRef: resourceRefFromProto(t.GetSelectedRef()),
			MarkedRefs:  marked,
		}
	case *scryv1.ViewState_Detail:
		d := v.Detail
		var gvr client.GVR
		if raw := d.GetGvr(); raw != "" {
			gvr = *client.NewGVR(raw)
		}
		return workspace.DetailView{
			Kind: detailKindFromProto(d.GetKind()),
			Ref:  resourceRefFromProto(d.GetRef()),
			GVR:  gvr,
		}
	case *scryv1.ViewState_Log:
		l := v.Log
		var gvr client.GVR
		if raw := l.GetGvr(); raw != "" {
			gvr = *client.NewGVR(raw)
		}
		return workspace.LogView{
			Ref:         resourceRefFromProto(l.GetRef()),
			GVR:         gvr,
			Container:   l.GetContainer(),
			Interleaved: l.GetInterleaved(),
			Follow:      l.GetFollow(),
			Filter:      l.GetFilter(),
		}
	case *scryv1.ViewState_Flow:
		return workspace.FlowView{Namespace: v.Flow.GetNamespace()}
	case *scryv1.ViewState_Gpu:
		return workspace.GPUView{}
	case *scryv1.ViewState_Drift:
		return workspace.DriftView{Namespace: v.Drift.GetNamespace()}
	default:
		return nil
	}
}

func resourceRefToProto(ref client.ResourceRef) *scryv1.ResourceRef {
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

func resourceRefFromProto(ref *scryv1.ResourceRef) client.ResourceRef {
	if ref == nil {
		return client.ResourceRef{}
	}
	return client.ResourceRef{
		Cluster:   ref.GetCluster(),
		Namespace: ref.GetNamespace(),
		Name:      ref.GetName(),
		Group:     ref.GetGroup(),
	}
}

func detailKindToProto(k workspace.DetailKind) scryv1.DetailKind {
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

func detailKindFromProto(k scryv1.DetailKind) workspace.DetailKind {
	switch k {
	case scryv1.DetailKind_DETAIL_KIND_YAML:
		return workspace.DetailYAML
	case scryv1.DetailKind_DETAIL_KIND_DESCRIBE:
		return workspace.DetailDescribe
	case scryv1.DetailKind_DETAIL_KIND_EVENTS:
		return workspace.DetailEvents
	default:
		return 0
	}
}

func drawerStateToProto(d workspace.DrawerState) scryv1.DrawerState {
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

func drawerStateFromProto(d scryv1.DrawerState) workspace.DrawerState {
	switch d {
	case scryv1.DrawerState_DRAWER_STATE_SIDE:
		return workspace.DrawerSide
	case scryv1.DrawerState_DRAWER_STATE_TAKEOVER:
		return workspace.DrawerTakeover
	default:
		return workspace.DrawerClosed
	}
}

// FormatWorkspaceContext formats the active workspace ViewState and its exact
// legal Capabilities (plus denial reasons) for inclusion inside the <scry>
// prompt block.
//
//nolint:gocritic // Value signature matches workspace.Capabilities.
func FormatWorkspaceContext(state workspace.State, caps workspace.CapabilitySet) string {
	var b strings.Builder
	writeWorkspaceHeader(&b, &state)

	allowed := caps.List()
	if len(allowed) > 0 {
		names := make([]string, len(allowed))
		for i, c := range allowed {
			names[i] = string(c)
		}
		fmt.Fprintf(&b, "legal workspace actions: %s\n", strings.Join(names, ", "))
	}

	// Group denied capabilities by denial reason so the prompt stays compact
	// while naming every disallowed action and its exact reason.
	var reasonOrder []string
	byReason := make(map[string][]string)
	for _, c := range allCapabilities {
		if caps.Has(c) {
			continue
		}
		reason := caps.DenyReason(c)
		if reason == "" {
			continue
		}
		if _, seen := byReason[reason]; !seen {
			reasonOrder = append(reasonOrder, reason)
		}
		byReason[reason] = append(byReason[reason], string(c))
	}
	if len(reasonOrder) > 0 {
		parts := make([]string, 0, len(reasonOrder))
		for _, reason := range reasonOrder {
			parts = append(parts, fmt.Sprintf("%s (%s)", strings.Join(byReason[reason], ", "), reason))
		}
		fmt.Fprintf(&b, "unavailable workspace actions: %s\n", strings.Join(parts, "; "))
	}

	return strings.TrimRight(b.String(), "\n")
}

// FormatProtoWorkspaceContext formats a proto WorkspaceState (including its
// server-computed CapabilitySet) for the <scry> prompt block. Returns "" when
// st is nil.
func FormatProtoWorkspaceContext(st *scryv1.WorkspaceState) string {
	if st == nil {
		return ""
	}
	domain := WorkspaceStateFromProto(st)
	var b strings.Builder
	writeWorkspaceHeader(&b, &domain)

	if pbCaps := st.GetCapabilities(); pbCaps != nil {
		if allowed := pbCaps.GetAllowed(); len(allowed) > 0 {
			names := make([]string, 0, len(allowed))
			for _, c := range allowed {
				if name := protoCapabilityName(c); name != "" {
					names = append(names, name)
				}
			}
			slices.Sort(names)
			if len(names) > 0 {
				fmt.Fprintf(&b, "legal workspace actions: %s\n", strings.Join(names, ", "))
			}
		}
		if denied := pbCaps.GetDenied(); len(denied) > 0 {
			var reasonOrder []string
			byReason := make(map[string][]string)
			for _, d := range denied {
				name := protoCapabilityName(d.GetCapability())
				reason := strings.TrimSpace(d.GetReason())
				if name == "" || reason == "" {
					continue
				}
				if _, seen := byReason[reason]; !seen {
					reasonOrder = append(reasonOrder, reason)
				}
				byReason[reason] = append(byReason[reason], name)
			}
			if len(reasonOrder) > 0 {
				parts := make([]string, 0, len(reasonOrder))
				for _, reason := range reasonOrder {
					slices.Sort(byReason[reason])
					parts = append(parts, fmt.Sprintf("%s (%s)", strings.Join(byReason[reason], ", "), reason))
				}
				fmt.Fprintf(&b, "unavailable workspace actions: %s\n", strings.Join(parts, "; "))
			}
		}
	}

	return strings.TrimRight(b.String(), "\n")
}

func writeTableHeader(b *strings.Builder, v *workspace.TableView) {
	fmt.Fprintf(b, "active view: table %s", v.GVR.String())
	if v.Namespace != "" {
		fmt.Fprintf(b, " in namespace %s", v.Namespace)
	}
	if v.Filter != "" {
		fmt.Fprintf(b, ", filter %q", v.Filter)
	}
	if v.FaultsOnly {
		b.WriteString(", faults_only=true")
	}
	if v.SortCol != "" {
		dir := "asc"
		if !v.SortAsc {
			dir = "desc"
		}
		fmt.Fprintf(b, ", sort=%s:%s", v.SortCol, dir)
	}
	if v.Wide {
		b.WriteString(", wide=true")
	}
	if v.Grouped {
		b.WriteString(", grouped=true")
	}
	b.WriteByte('\n')
	if !v.SelectedRef.IsZero() {
		if v.SelectedRef.IsGroup() {
			fmt.Fprintf(b, "selected row: %s (multi-cluster group row)\n", v.SelectedRef.Display())
		} else {
			fmt.Fprintf(b, "selected row: %s\n", v.SelectedRef.Display())
		}
	}
	if len(v.MarkedRefs) > 0 {
		marked := make([]string, len(v.MarkedRefs))
		for i, m := range v.MarkedRefs {
			marked[i] = m.Display()
		}
		fmt.Fprintf(b, "marked rows (%d): %s\n", len(marked), strings.Join(marked, ", "))
	}
}

func writeWorkspaceHeader(b *strings.Builder, state *workspace.State) {
	wsID := state.WorkspaceID
	if wsID == "" {
		wsID = defaultWorkspaceID
	}
	fmt.Fprintf(b, "workspace: %s (rev %d, stack depth %d, drawer %s)\n", wsID, state.Revision, len(state.Stack), state.Drawer.String())

	if len(state.Fleet.Contexts) > 0 {
		fmt.Fprintf(b, "workspace fleet: %s", strings.Join(state.Fleet.Contexts, ", "))
		if state.Fleet.Primary != "" {
			fmt.Fprintf(b, " (primary: %s)", state.Fleet.Primary)
		}
		b.WriteByte('\n')
	}

	top := state.Top()
	if top == nil {
		b.WriteString("active view: none\n")
		return
	}

	switch v := top.(type) {
	case workspace.TableView:
		writeTableHeader(b, &v)
	case workspace.DetailView:
		fmt.Fprintf(b, "active view: detail (%s) %s\n", v.Kind.String(), v.Ref.Display())
	case workspace.LogView:
		fmt.Fprintf(b, "active view: log %s", v.Ref.Display())
		if v.Container != "" {
			fmt.Fprintf(b, " container=%s", v.Container)
		}
		if v.Interleaved {
			b.WriteString(" (interleaved)")
		}
		if v.Follow {
			b.WriteString(", follow=true")
		}
		if v.Filter != "" {
			fmt.Fprintf(b, ", filter %q", v.Filter)
		}
		b.WriteByte('\n')
	case workspace.FlowView:
		fmt.Fprintf(b, "active view: flow in namespace %s\n", v.Namespace)
	case workspace.GPUView:
		b.WriteString("active view: gpu\n")
	case workspace.DriftView:
		fmt.Fprintf(b, "active view: drift in namespace %s\n", v.Namespace)
	default:
		fmt.Fprintf(b, "active view: %s\n", top.ViewKind())
	}
}

// CapabilitySetFromProto converts a server-computed proto CapabilitySet into a
// domain workspace.CapabilitySet.
func CapabilitySetFromProto(pb *scryv1.CapabilitySet) workspace.CapabilitySet {
	if pb == nil {
		return workspace.NewCapabilitySet(nil, nil)
	}
	allowed := make([]workspace.Capability, 0, len(pb.GetAllowed()))
	for _, c := range pb.GetAllowed() {
		if dc, ok := protoToCapability(c); ok {
			allowed = append(allowed, dc)
		}
	}
	denied := make(map[workspace.Capability]string, len(pb.GetDenied()))
	for _, d := range pb.GetDenied() {
		if dc, ok := protoToCapability(d.GetCapability()); ok && d.GetReason() != "" {
			denied[dc] = d.GetReason()
		}
	}
	return workspace.NewCapabilitySet(allowed, denied)
}

func protoToCapability(c scryv1.Capability) (workspace.Capability, bool) {
	switch c {
	case scryv1.Capability_CAPABILITY_PUSH_VIEW:
		return workspace.CapPushView, true
	case scryv1.Capability_CAPABILITY_POP_VIEW:
		return workspace.CapPopView, true
	case scryv1.Capability_CAPABILITY_FILTER:
		return workspace.CapFilter, true
	case scryv1.Capability_CAPABILITY_CLEAR_FILTER:
		return workspace.CapClearFilter, true
	case scryv1.Capability_CAPABILITY_FAULTS_ONLY:
		return workspace.CapFaultsOnly, true
	case scryv1.Capability_CAPABILITY_SORT:
		return workspace.CapSort, true
	case scryv1.Capability_CAPABILITY_WIDE:
		return workspace.CapWide, true
	case scryv1.Capability_CAPABILITY_GROUPED:
		return workspace.CapGrouped, true
	case scryv1.Capability_CAPABILITY_SET_FLEET:
		return workspace.CapSetFleet, true
	case scryv1.Capability_CAPABILITY_SET_NAMESPACE:
		return workspace.CapSetNamespace, true
	case scryv1.Capability_CAPABILITY_SELECT_REF:
		return workspace.CapSelectRef, true
	case scryv1.Capability_CAPABILITY_MARK_REF:
		return workspace.CapMark, true
	case scryv1.Capability_CAPABILITY_CLEAR_MARKS:
		return workspace.CapClearMarks, true
	case scryv1.Capability_CAPABILITY_OPEN_DETAIL:
		return workspace.CapOpenDetail, true
	case scryv1.Capability_CAPABILITY_OPEN_LOGS:
		return workspace.CapOpenLogs, true
	case scryv1.Capability_CAPABILITY_SET_DRAWER:
		return workspace.CapSetDrawer, true
	case scryv1.Capability_CAPABILITY_SELECT_AGENT:
		return workspace.CapSelectAgent, true
	case scryv1.Capability_CAPABILITY_MUTATE:
		return workspace.CapMutateSelected, true
	default:
		return "", false
	}
}

func protoCapabilityName(c scryv1.Capability) string {
	if dc, ok := protoToCapability(c); ok {
		return string(dc)
	}
	switch c {
	case scryv1.Capability_CAPABILITY_EXEC:
		return "exec"
	case scryv1.Capability_CAPABILITY_PORT_FORWARD:
		return "port_forward"
	default:
		return ""
	}
}
