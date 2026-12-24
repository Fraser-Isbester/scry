// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/client"
)

func baseFleet() FleetSelection {
	return FleetSelection{
		Contexts: []string{"prod-us", "prod-eu"},
		Primary:  "prod-us",
	}
}

func baseEnv() Env {
	return Env{
		ReadOnlyContexts: map[string]bool{
			"prod-eu": true,
		},
		ReachableContexts: map[string]bool{
			"prod-us": true,
			"prod-eu": true,
		},
	}
}

func sampleTableView() TableView {
	return TableView{
		GVR:         *client.PodGVR,
		Namespace:   client.DefaultNamespace,
		SelectedRef: client.NewResourceRef("prod-us", "default/api-0"),
		MarkedRefs:  []client.ResourceRef{client.NewResourceRef("prod-us", "default/api-0")},
	}
}

func TestReduceExhaustiveMatrix(t *testing.T) {
	podRef := client.NewResourceRef("prod-us", "default/web-0")

	views := []struct {
		name  string
		stack []ViewState
	}{
		{name: "empty", stack: nil},
		{name: "table_root", stack: []ViewState{sampleTableView()}},
		{name: "table_nested", stack: []ViewState{GPUView{}, sampleTableView()}},
		{name: "detail_root", stack: []ViewState{DetailView{Kind: DetailYAML, Ref: podRef}}},
		{name: "detail_nested", stack: []ViewState{sampleTableView(), DetailView{Kind: DetailYAML, Ref: podRef}}},
		{name: "log_root", stack: []ViewState{LogView{Ref: podRef, Container: "app", Follow: true}}},
		{name: "log_nested", stack: []ViewState{sampleTableView(), LogView{Ref: podRef, Container: "app", Follow: true}}},
		{name: "flow_root", stack: []ViewState{FlowView{Namespace: client.NamespaceAll}}},
		{name: "flow_nested", stack: []ViewState{sampleTableView(), FlowView{Namespace: client.NamespaceAll}}},
		{name: "gpu_root", stack: []ViewState{GPUView{}}},
		{name: "gpu_nested", stack: []ViewState{sampleTableView(), GPUView{}}},
		{name: "drift_root", stack: []ViewState{DriftView{Namespace: client.NamespaceAll}}},
		{name: "drift_nested", stack: []ViewState{sampleTableView(), DriftView{Namespace: client.NamespaceAll}}},
	}

	commands := []struct {
		name string
		cmd  Command
		cap  Capability
	}{
		{name: "PushView", cmd: PushView{View: GPUView{}}, cap: CapPushView},
		{name: "PopView", cmd: PopView{}, cap: CapPopView},
		{name: "SetFilter", cmd: SetFilter{Filter: "nginx"}, cap: CapFilter},
		{name: "ClearFilter", cmd: ClearFilter{}, cap: CapClearFilter},
		{name: "SetFaultsOnly", cmd: SetFaultsOnly{Enabled: true}, cap: CapFaultsOnly},
		{name: "SetSort", cmd: SetSort{Column: "NAME", Asc: true}, cap: CapSort},
		{name: "SetWide", cmd: SetWide{Enabled: true}, cap: CapWide},
		{name: "SetGrouped", cmd: SetGrouped{Enabled: true}, cap: CapGrouped},
		{name: "SetFleet", cmd: SetFleet{Fleet: FleetSelection{Contexts: []string{"prod-us"}, Primary: "prod-us"}}, cap: CapSetFleet},
		{name: "SetNamespace", cmd: SetNamespace{Namespace: "kube-system"}, cap: CapSetNamespace},
		{name: "SelectRef", cmd: SelectRef{Ref: podRef}, cap: CapSelectRef},
		{name: "ToggleMark", cmd: ToggleMark{Ref: podRef}, cap: CapMark},
		{name: "ClearMarks", cmd: ClearMarks{}, cap: CapClearMarks},
		{name: "OpenDetail", cmd: OpenDetail{Kind: DetailDescribe, Ref: podRef}, cap: CapOpenDetail},
		{name: "OpenLogs", cmd: OpenLogs{Ref: podRef, Container: "app", Follow: true}, cap: CapOpenLogs},
		{name: "SetDrawer", cmd: SetDrawer{State: DrawerSide}, cap: CapSetDrawer},
		{name: "SelectAgent", cmd: SelectAgent{AgentID: "agent-1"}, cap: CapSelectAgent},
	}

	// Expected legality table by view prefix (pop depends on stack depth > 1).
	expectedByView := map[string]map[Capability]bool{
		"empty": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
		},
		"table": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
			CapFilter: true, CapClearFilter: true, CapFaultsOnly: true, CapSort: true,
			CapWide: true, CapGrouped: true, CapSetNamespace: true, CapSelectRef: true,
			CapMark: true, CapClearMarks: true, CapOpenDetail: true, CapOpenLogs: true,
		},
		"detail": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
		},
		"log": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
			CapFilter: true, CapClearFilter: true,
		},
		"flow": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
			CapSetNamespace: true,
		},
		"gpu": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
		},
		"drift": {
			CapPushView: true, CapSetFleet: true, CapSetDrawer: true, CapSelectAgent: true,
			CapSetNamespace: true,
		},
	}

	env := baseEnv()

	for _, vw := range views {
		viewFamily := vw.name
		if idx := slices.Index([]byte(viewFamily), '_'); idx > 0 {
			viewFamily = viewFamily[:idx]
		}

		for _, tc := range commands {
			t.Run(vw.name+"/"+tc.name, func(t *testing.T) {
				cur := State{
					Revision:    5,
					WorkspaceID: "ws-1",
					Fleet:       baseFleet(),
					Stack:       vw.stack,
				}
				caps := Capabilities(cur, env)

				wantAllowed := expectedByView[viewFamily][tc.cap]
				if tc.cap == CapPopView {
					wantAllowed = len(vw.stack) > 1
				}

				if got := caps.Has(tc.cap); got != wantAllowed {
					t.Fatalf("Capabilities.Has(%s) = %v, want %v (reason=%q)", tc.cap, got, wantAllowed, caps.DenyReason(tc.cap))
				}
				if !wantAllowed && caps.DenyReason(tc.cap) == "" {
					t.Fatalf("Capabilities.DenyReason(%s) is empty for disallowed capability", tc.cap)
				}

				next, _, err := Reduce(cur, tc.cmd, env)
				if wantAllowed {
					if err != nil {
						t.Fatalf("Reduce(%s) unexpected error: %v", tc.name, err)
					}
					if next.Revision != cur.Revision+1 {
						t.Fatalf("Revision = %d, want %d", next.Revision, cur.Revision+1)
					}
				} else {
					if !errors.Is(err, ErrIllegalTransition) {
						t.Fatalf("Reduce(%s) err = %v, want ErrIllegalTransition", tc.name, err)
					}
					if next.Revision != cur.Revision {
						t.Fatalf("failed Reduce mutated Revision: got %d, want %d", next.Revision, cur.Revision)
					}
				}
			})
		}
	}
}

func TestCapabilitiesEnvGating(t *testing.T) {
	writableRef := client.NewResourceRef("prod-us", "default/web-0")
	readOnlyRef := client.NewResourceRef("prod-eu", "default/web-0")
	groupRef := client.NewGroupRef("default/web-0")
	unqualifiedRef := client.NewResourceRef("", "default/web-0")

	t.Run("cluster-scoped table denies SetNamespace", func(t *testing.T) {
		st := State{
			Fleet: baseFleet(),
			Stack: []ViewState{TableView{GVR: *client.NodeGVR, Namespace: client.NamespaceAll}},
		}
		env := baseEnv()
		env.View.Namespaced = BoolPtr(false)

		caps := Capabilities(st, env)
		if caps.Has(CapSetNamespace) {
			t.Fatal("expected CapSetNamespace to be denied for cluster-scoped resource")
		}
		if _, _, err := Reduce(st, SetNamespace{Namespace: "default"}, env); !errors.Is(err, ErrIllegalTransition) {
			t.Fatalf("expected ErrIllegalTransition, got %v", err)
		}
	})

	t.Run("non-loggable table denies OpenLogs", func(t *testing.T) {
		st := State{
			Fleet: baseFleet(),
			Stack: []ViewState{TableView{GVR: *client.CmGVR, Namespace: "default", SelectedRef: writableRef}},
		}
		env := baseEnv()
		env.View.SupportsLogs = BoolPtr(false)

		caps := Capabilities(st, env)
		if caps.Has(CapOpenLogs) {
			t.Fatal("expected CapOpenLogs to be denied when SupportsLogs=false")
		}
		if _, _, err := Reduce(st, OpenLogs{Ref: writableRef}, env); !errors.Is(err, ErrIllegalTransition) {
			t.Fatalf("expected ErrIllegalTransition, got %v", err)
		}
	})

	t.Run("CapMutateSelected respects read-only, group rows, reachability, and writability", func(t *testing.T) {
		cases := []struct {
			name string
			ref  client.ResourceRef
			env  Env
			want bool
		}{
			{
				name: "writable reachable cluster",
				ref:  writableRef,
				env:  baseEnv(),
				want: true,
			},
			{
				name: "unqualified uses writable primary",
				ref:  unqualifiedRef,
				env:  baseEnv(),
				want: true,
			},
			{
				name: "read-only cluster denied",
				ref:  readOnlyRef,
				env:  baseEnv(),
				want: false,
			},
			{
				name: "group row denied",
				ref:  groupRef,
				env:  baseEnv(),
				want: false,
			},
			{
				name: "empty selection denied",
				ref:  client.ResourceRef{},
				env:  baseEnv(),
				want: false,
			},
			{
				name: "unreachable cluster denied",
				ref:  writableRef,
				env: Env{
					ReachableContexts: map[string]bool{"prod-us": false},
				},
				want: false,
			},
			{
				name: "view metadata Writable=false denied",
				ref:  writableRef,
				env: Env{
					ReachableContexts: map[string]bool{"prod-us": true},
					View:              ViewMeta{Writable: BoolPtr(false)},
				},
				want: false,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tableState := State{
					Fleet: baseFleet(),
					Stack: []ViewState{TableView{GVR: *client.PodGVR, SelectedRef: tc.ref}},
				}
				caps := Capabilities(tableState, tc.env)
				if got := caps.Has(CapMutateSelected); got != tc.want {
					t.Fatalf("TableView CapMutateSelected = %v, want %v (reason=%q)", got, tc.want, caps.DenyReason(CapMutateSelected))
				}

				detailState := State{
					Fleet: baseFleet(),
					Stack: []ViewState{DetailView{Kind: DetailYAML, Ref: tc.ref}},
				}
				dcaps := Capabilities(detailState, tc.env)
				if got := dcaps.Has(CapMutateSelected); got != tc.want {
					t.Fatalf("DetailView CapMutateSelected = %v, want %v (reason=%q)", got, tc.want, dcaps.DenyReason(CapMutateSelected))
				}
			})
		}
	})

	t.Run("CapabilitySet.List is sorted and Clone is independent", func(t *testing.T) {
		st := State{Fleet: baseFleet(), Stack: []ViewState{sampleTableView()}}
		cs := Capabilities(st, baseEnv())
		list := cs.List()
		if !slices.IsSorted(list) {
			t.Fatalf("CapabilitySet.List() is not sorted: %v", list)
		}
		cp := cs.Clone()
		if !slices.Equal(cs.List(), cp.List()) {
			t.Fatalf("cloned CapabilitySet differs: %v vs %v", cs.List(), cp.List())
		}
	})
}

func TestNamespaceNormalization(t *testing.T) {
	aliases := []string{"", "all", "ALL", "-", "*", "all-namespaces", "  All-Namespaces  "}
	for _, raw := range aliases {
		if got := NormalizeNamespace(raw); got != client.NamespaceAll {
			t.Fatalf("NormalizeNamespace(%q) = %q, want %q", raw, got, client.NamespaceAll)
		}
	}
	if got := NormalizeNamespace("  kube-system  "); got != "kube-system" {
		t.Fatalf("NormalizeNamespace trimmed = %q, want kube-system", got)
	}

	env := baseEnv()
	cur := State{
		Fleet: baseFleet(),
		Stack: []ViewState{sampleTableView()},
	}

	for _, raw := range aliases {
		next, effects, err := Reduce(cur, SetNamespace{Namespace: raw}, env)
		if err != nil {
			t.Fatalf("SetNamespace(%q) failed: %v", raw, err)
		}
		tv := next.Top().(TableView)
		if tv.Namespace != client.NamespaceAll {
			t.Fatalf("SetNamespace(%q) -> %q, want %q", raw, tv.Namespace, client.NamespaceAll)
		}
		if !tv.SelectedRef.IsZero() || len(tv.MarkedRefs) != 0 {
			t.Fatalf("expected namespace change to clear selection and marks, got sel=%v marks=%v", tv.SelectedRef, tv.MarkedRefs)
		}
		if len(effects) != 1 || effects[0].EffectName() != "subscribe_table" {
			t.Fatalf("expected EffectSubscribeTable, got %v", effects)
		}
	}

	// PushView also normalizes namespaces for TableView, FlowView, and DriftView.
	next, _, err := Reduce(cur, PushView{View: FlowView{Namespace: "all-namespaces"}}, env)
	if err != nil {
		t.Fatalf("PushView(FlowView) failed: %v", err)
	}
	if fv := next.Top().(FlowView); fv.Namespace != client.NamespaceAll {
		t.Fatalf("FlowView.Namespace = %q, want %q", fv.Namespace, client.NamespaceAll)
	}

	next, _, err = Reduce(next, PushView{View: DriftView{Namespace: "*"}}, env)
	if err != nil {
		t.Fatalf("PushView(DriftView) failed: %v", err)
	}
	if dv := next.Top().(DriftView); dv.Namespace != client.NamespaceAll {
		t.Fatalf("DriftView.Namespace = %q, want %q", dv.Namespace, client.NamespaceAll)
	}
}

//nolint:gocyclo // One scenario, told in order.
func TestReduceValidationAndEffects(t *testing.T) {
	env := baseEnv()
	cur := State{
		Revision: 1,
		Fleet:    baseFleet(),
		Stack:    []ViewState{sampleTableView()},
	}

	t.Run("nil command", func(t *testing.T) {
		if _, _, err := Reduce(cur, nil, env); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("got %v, want ErrInvalidCommand", err)
		}
	})

	t.Run("invalid drawer state", func(t *testing.T) {
		if _, _, err := Reduce(cur, SetDrawer{State: DrawerState(99)}, env); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("got %v, want ErrInvalidCommand", err)
		}
	})

	t.Run("empty sort column", func(t *testing.T) {
		if _, _, err := Reduce(cur, SetSort{Column: "   ", Asc: true}, env); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("got %v, want ErrInvalidCommand", err)
		}
	})

	t.Run("SetFleet validation", func(t *testing.T) {
		if _, _, err := Reduce(cur, SetFleet{}, env); !errors.Is(err, ErrInvalidFleet) {
			t.Fatalf("empty fleet: got %v, want ErrInvalidFleet", err)
		}
		if _, _, err := Reduce(cur, SetFleet{Fleet: FleetSelection{Contexts: []string{"  "}}}, env); !errors.Is(err, ErrInvalidFleet) {
			t.Fatalf("blank context: got %v, want ErrInvalidFleet", err)
		}
		if _, _, err := Reduce(cur, SetFleet{Fleet: FleetSelection{Contexts: []string{"prod-us"}, Primary: "other"}}, env); !errors.Is(err, ErrInvalidFleet) {
			t.Fatalf("bad primary: got %v, want ErrInvalidFleet", err)
		}
		if _, _, err := Reduce(cur, SetFleet{Fleet: FleetSelection{Contexts: []string{"offline-cluster"}}}, env); !errors.Is(err, ErrUnreachableCluster) {
			t.Fatalf("unreachable cluster: got %v, want ErrUnreachableCluster", err)
		}

		// Deduplicates contexts, defaults primary to first, emits switch + view refresh.
		next, effects, err := Reduce(cur, SetFleet{Fleet: FleetSelection{Contexts: []string{"prod-eu", "prod-us", "prod-eu"}}}, env)
		if err != nil {
			t.Fatalf("valid SetFleet failed: %v", err)
		}
		if !slices.Equal(next.Fleet.Contexts, []string{"prod-eu", "prod-us"}) || next.Fleet.Primary != "prod-eu" {
			t.Fatalf("unexpected fleet: %+v", next.Fleet)
		}
		if len(effects) != 2 || effects[0].EffectName() != "switch_fleet" || effects[1].EffectName() != "subscribe_table" {
			t.Fatalf("unexpected effects: %v", effects)
		}
	})

	t.Run("SelectRef and ToggleMark rules", func(t *testing.T) {
		otherClusterRef := client.NewResourceRef("other", "default/pod-0")
		if _, _, err := Reduce(cur, SelectRef{Ref: otherClusterRef}, env); !errors.Is(err, ErrInvalidTarget) {
			t.Fatalf("out-of-fleet select: got %v, want ErrInvalidTarget", err)
		}
		// Zero ref clears selection.
		next, _, err := Reduce(cur, SelectRef{}, env)
		if err != nil {
			t.Fatalf("clear selection failed: %v", err)
		}
		if !next.Top().(TableView).SelectedRef.IsZero() {
			t.Fatal("expected SelectedRef to be cleared")
		}

		// Group row cannot be marked.
		if _, _, err = Reduce(cur, ToggleMark{Ref: client.NewGroupRef("default/web")}, env); !errors.Is(err, ErrGroupRow) {
			t.Fatalf("group mark: got %v, want ErrGroupRow", err)
		}

		// Toggle existing mark removes it; toggling again adds it back.
		existing := cur.Top().(TableView).MarkedRefs[0]
		next, _, err = Reduce(cur, ToggleMark{Ref: existing}, env)
		if err != nil {
			t.Fatalf("toggle off failed: %v", err)
		}
		if len(next.Top().(TableView).MarkedRefs) != 0 {
			t.Fatalf("expected mark removed, got %v", next.Top().(TableView).MarkedRefs)
		}
		next, _, err = Reduce(next, ToggleMark{Ref: existing}, env)
		if err != nil {
			t.Fatalf("toggle on failed: %v", err)
		}
		if len(next.Top().(TableView).MarkedRefs) != 1 {
			t.Fatalf("expected mark added, got %v", next.Top().(TableView).MarkedRefs)
		}
	})

	t.Run("OpenDetail and OpenLogs fallback and group checks", func(t *testing.T) {
		// OpenDetail with zero Ref falls back to TableView.SelectedRef.
		next, effects, err := Reduce(cur, OpenDetail{Kind: DetailYAML}, env)
		if err != nil {
			t.Fatalf("OpenDetail fallback failed: %v", err)
		}
		dv := next.Top().(DetailView)
		if dv.Kind != DetailYAML || dv.Ref != cur.Top().(TableView).SelectedRef {
			t.Fatalf("unexpected DetailView: %+v", dv)
		}
		if len(effects) != 1 || effects[0].EffectName() != "fetch_detail" {
			t.Fatalf("unexpected effects: %v", effects)
		}

		// PopView returns to TableView and re-emits EffectSubscribeTable.
		popped, popEffects, err := Reduce(next, PopView{}, env)
		if err != nil {
			t.Fatalf("PopView failed: %v", err)
		}
		if len(popped.Stack) != 1 || popped.Top().ViewKind() != ViewTable {
			t.Fatalf("unexpected stack after pop: %+v", popped.Stack)
		}
		if len(popEffects) != 1 || popEffects[0].EffectName() != "subscribe_table" {
			t.Fatalf("unexpected pop effects: %v", popEffects)
		}

		// OpenDetail rejects group row and invalid DetailKind.
		if _, _, err = Reduce(cur, OpenDetail{Kind: DetailYAML, Ref: client.NewGroupRef("default/web")}, env); !errors.Is(err, ErrGroupRow) {
			t.Fatalf("group detail: got %v, want ErrGroupRow", err)
		}
		if _, _, err = Reduce(cur, OpenDetail{Kind: DetailKind(0)}, env); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("invalid detail kind: got %v, want ErrInvalidCommand", err)
		}

		// OpenLogs rejects non-interleaved group row, allows interleaved group row.
		if _, _, err = Reduce(cur, OpenLogs{Ref: client.NewGroupRef("default/web"), Interleaved: false}, env); !errors.Is(err, ErrGroupRow) {
			t.Fatalf("non-interleaved group logs: got %v, want ErrGroupRow", err)
		}
		logState, logEffects, err := Reduce(cur, OpenLogs{Ref: client.NewGroupRef("default/web"), Interleaved: true, Follow: true}, env)
		if err != nil {
			t.Fatalf("interleaved group logs failed: %v", err)
		}
		if lv := logState.Top().(LogView); !lv.Interleaved || !lv.Follow {
			t.Fatalf("unexpected LogView: %+v", lv)
		}
		if len(logEffects) != 1 || logEffects[0].EffectName() != "stream_logs" {
			t.Fatalf("unexpected log effects: %v", logEffects)
		}
	})

	t.Run("PushView rejects nil and empty GVR", func(t *testing.T) {
		if _, _, err := Reduce(cur, PushView{}, env); !errors.Is(err, ErrInvalidView) {
			t.Fatalf("nil view: got %v, want ErrInvalidView", err)
		}
		if _, _, err := Reduce(cur, PushView{View: TableView{}}, env); !errors.Is(err, ErrInvalidView) {
			t.Fatalf("empty GVR: got %v, want ErrInvalidView", err)
		}
	})
}

func TestImmutability(t *testing.T) {
	orig := State{
		Revision:    1,
		WorkspaceID: "ws-imm",
		Fleet:       baseFleet(),
		Stack:       []ViewState{sampleTableView()},
	}

	store := NewStore(orig, baseEnv)

	// Mutate original slices after NewStore.
	orig.Fleet.Contexts[0] = "corrupted"
	orig.Stack[0].(TableView).MarkedRefs[0] = client.NewResourceRef("bad", "x/y")

	snap := store.Snapshot()
	if snap.Fleet.Contexts[0] != "prod-us" {
		t.Fatalf("store aliased input Fleet.Contexts: %v", snap.Fleet.Contexts)
	}
	if snap.Top().(TableView).MarkedRefs[0].Cluster != "prod-us" {
		t.Fatalf("store aliased input MarkedRefs: %v", snap.Top().(TableView).MarkedRefs)
	}

	// Mutate snapshot returned by Store.Snapshot.
	snap.Fleet.Contexts[0] = "mutated-snap"
	snap.Top().(TableView).MarkedRefs[0] = client.NewResourceRef("mutated", "a/b")

	snap2 := store.Snapshot()
	if snap2.Fleet.Contexts[0] != "prod-us" {
		t.Fatalf("Snapshot() aliased store Fleet.Contexts: %v", snap2.Fleet.Contexts)
	}
	if snap2.Top().(TableView).MarkedRefs[0].Cluster != "prod-us" {
		t.Fatalf("Snapshot() aliased store MarkedRefs: %v", snap2.Top().(TableView).MarkedRefs)
	}

	// Mutate output of Reduce and verify input state is untouched.
	before := snap2.Clone()
	after, _, err := Reduce(before, SetFilter{Filter: "foo"}, baseEnv())
	if err != nil {
		t.Fatalf("Reduce failed: %v", err)
	}
	after.Fleet.Contexts[0] = "changed"
	after.Top().(TableView).MarkedRefs[0] = client.NewResourceRef("changed", "a/b")

	if before.Fleet.Contexts[0] != "prod-us" {
		t.Fatalf("Reduce aliased Fleet.Contexts")
	}
	if before.Top().(TableView).MarkedRefs[0].Cluster != "prod-us" {
		t.Fatalf("Reduce aliased MarkedRefs")
	}
}

func TestStoreSubscribeReplayAndBackpressure(t *testing.T) {
	initial := State{
		Revision:    1,
		WorkspaceID: "ws-sub",
		Fleet:       baseFleet(),
		Stack:       []ViewState{sampleTableView()},
	}

	t.Run("snapshot then live deltas when sinceRev is 0", func(t *testing.T) {
		store := NewStore(initial, baseEnv)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		ch, err := store.Subscribe(ctx, 0)
		if err != nil {
			t.Fatalf("Subscribe failed: %v", err)
		}

		ev := recvEvent(t, ch)
		if ev.Kind != EventSnapshot || ev.Revision != 1 {
			t.Fatalf("first event = (%s, rev=%d), want (snapshot, rev=1)", ev.Kind, ev.Revision)
		}

		if _, _, err = store.Dispatch(SetFilter{Filter: "api"}); err != nil {
			t.Fatalf("Dispatch failed: %v", err)
		}
		ev2 := recvEvent(t, ch)
		if ev2.Kind != EventDelta || ev2.Revision != 2 || ev2.State.Top().(TableView).Filter != "api" {
			t.Fatalf("second event unexpected: %+v", ev2)
		}
	})

	t.Run("delta replay when sinceRev is within retained history", func(t *testing.T) {
		store := NewStore(initial, baseEnv, WithMaxHistory(10))
		for i := range 4 {
			if _, _, err := store.Dispatch(SetFilter{Filter: fmt.Sprintf("f-%d", i)}); err != nil {
				t.Fatalf("Dispatch %d failed: %v", i, err)
			}
		}
		// Current revision is 5 (revisions 2,3,4,5 in history).
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		ch, err := store.Subscribe(ctx, 2)
		if err != nil {
			t.Fatalf("Subscribe(2) failed: %v", err)
		}
		for wantRev := uint64(3); wantRev <= 5; wantRev++ {
			ev := recvEvent(t, ch)
			if ev.Kind != EventDelta || ev.Revision != wantRev {
				t.Fatalf("replayed event = (%s, rev=%d), want (delta, rev=%d)", ev.Kind, ev.Revision, wantRev)
			}
		}

		// Live update after replay.
		if _, _, err = store.Dispatch(ClearFilter{}); err != nil {
			t.Fatalf("ClearFilter failed: %v", err)
		}
		live := recvEvent(t, ch)
		if live.Kind != EventDelta || live.Revision != 6 {
			t.Fatalf("live event = (%s, rev=%d), want (delta, rev=6)", live.Kind, live.Revision)
		}
	})

	t.Run("evicted sinceRev falls back to snapshot", func(t *testing.T) {
		store := NewStore(initial, baseEnv, WithMaxHistory(3))
		for i := range 6 {
			if _, _, err := store.Dispatch(SetFilter{Filter: fmt.Sprintf("f-%d", i)}); err != nil {
				t.Fatalf("Dispatch %d failed: %v", i, err)
			}
		}
		// Current rev is 7; retained history is [5, 6, 7], so sinceRev=2 was evicted.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		ch, err := store.Subscribe(ctx, 2)
		if err != nil {
			t.Fatalf("Subscribe(2) failed: %v", err)
		}
		ev := recvEvent(t, ch)
		if ev.Kind != EventSnapshot || ev.Revision != 7 {
			t.Fatalf("evicted replay = (%s, rev=%d), want (snapshot, rev=7)", ev.Kind, ev.Revision)
		}
	})

	t.Run("slow subscriber does not block Dispatch and gets snapshot resync", func(t *testing.T) {
		store := NewStore(initial, baseEnv, WithSubBuffer(2))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		ch, err := store.Subscribe(ctx, 0)
		if err != nil {
			t.Fatalf("Subscribe failed: %v", err)
		}

		done := make(chan struct{})
		go func() {
			for i := range 30 {
				_, _, _ = store.Dispatch(SetFilter{Filter: fmt.Sprintf("burst-%d", i)})
			}
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Dispatch blocked on slow subscriber")
		}

		// Drain buffered events and confirm we see a resync snapshot with latest revision.
		var sawSnapshot bool
		var lastRev uint64
		for {
			select {
			case ev := <-ch:
				if ev.Kind == EventSnapshot {
					sawSnapshot = true
				}
				lastRev = ev.Revision
			default:
				goto drained
			}
		}
	drained:
		if !sawSnapshot || lastRev != 31 {
			t.Fatalf("expected resync snapshot at rev 31, got sawSnapshot=%v lastRev=%d", sawSnapshot, lastRev)
		}
	})

	t.Run("nil or canceled context rejected", func(t *testing.T) {
		store := NewStore(initial, baseEnv)
		//nolint:staticcheck // Intentionally testing nil context handling.
		if _, err := store.Subscribe(nil, 0); !errors.Is(err, ErrNilContext) {
			t.Fatalf("nil ctx: got %v, want ErrNilContext", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := store.Subscribe(ctx, 0); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled ctx: got %v, want context.Canceled", err)
		}
	})
}

func TestStoreConcurrentAccessAndReplayRace(t *testing.T) {
	store := NewStore(State{
		Revision:    1,
		WorkspaceID: "ws-race",
		Fleet:       baseFleet(),
		Stack:       []ViewState{sampleTableView()},
	}, baseEnv, WithMaxHistory(32), WithSubBuffer(16))

	var wg sync.WaitGroup

	// Concurrent writers.
	for w := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 40 {
				switch i % 4 {
				case 0:
					_, _, _ = store.Dispatch(SetFilter{Filter: fmt.Sprintf("w%d-%d", id, i)})
				case 1:
					_, _, _ = store.Dispatch(SetFaultsOnly{Enabled: i%2 == 0})
				case 2:
					_, _, _ = store.Dispatch(SetWide{Enabled: i%2 == 1})
				case 3:
					_, _, _ = store.Dispatch(SetDrawer{State: DrawerState(i % 3)})
				}
			}
		}(w)
	}

	// Concurrent readers & subscribers with varying sinceRev values.
	for r := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 10 {
				snap := store.Snapshot()
				_ = store.Capabilities()

				ctx, cancel := context.WithCancel(context.Background())
				since := uint64(0)
				if i%2 == 1 && snap.Revision > 2 {
					since = snap.Revision - 2
				}
				ch, err := store.Subscribe(ctx, since)
				if err != nil {
					cancel()
					continue
				}
				// Read a few events, then cancel while writers are active.
				for range 3 {
					select {
					case _, ok := <-ch:
						if !ok {
							break
						}
					case <-time.After(5 * time.Millisecond):
					}
				}
				cancel()
				// Drain until closed to verify channel closes cleanly on cancel.
				for range ch {
				}
				_ = id
			}
		}(r)
	}

	wg.Wait()

	final := store.Snapshot()
	if final.Revision != 1+4*40 {
		t.Fatalf("final Revision = %d, want %d", final.Revision, 1+4*40)
	}
}

func recvEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("event channel closed unexpectedly")
		}
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event")
		return Event{}
	}
}

func TestDetailAndLogViewGVRAndFilterPropagation(t *testing.T) {
	podGVR := *client.NewGVR("v1/pods")
	ref := client.NewResourceRef("prod-us", "payments/api-0")
	base := State{
		Revision:    1,
		WorkspaceID: "ws-gvr",
		Fleet:       baseFleet(),
		Stack: []ViewState{
			TableView{
				GVR:         podGVR,
				Namespace:   "payments",
				SelectedRef: ref,
			},
		},
	}

	nextDetail, effects, err := Reduce(base, OpenDetail{Kind: DetailDescribe}, baseEnv())
	if err != nil {
		t.Fatalf("OpenDetail failed: %v", err)
	}
	dv, ok := nextDetail.Top().(DetailView)
	if !ok {
		t.Fatalf("top view = %T, want DetailView", nextDetail.Top())
	}
	if dv.GVR != podGVR {
		t.Fatalf("DetailView.GVR = %q, want %q", dv.GVR, podGVR)
	}
	if len(effects) != 1 {
		t.Fatalf("effects len = %d, want 1", len(effects))
	}
	if eff, isFetch := effects[0].(EffectFetchDetail); !isFetch || eff.View.GVR != podGVR {
		t.Fatalf("effect = %#v, want EffectFetchDetail with GVR %q", effects[0], podGVR)
	}

	nextLogs, effects, err := Reduce(base, OpenLogs{
		Container:   "app",
		Interleaved: true,
		Follow:      true,
		Filter:      "ERROR|WARN",
	}, baseEnv())
	if err != nil {
		t.Fatalf("OpenLogs failed: %v", err)
	}
	lv, ok := nextLogs.Top().(LogView)
	if !ok {
		t.Fatalf("top view = %T, want LogView", nextLogs.Top())
	}
	if lv.GVR != podGVR {
		t.Fatalf("LogView.GVR = %q, want %q", lv.GVR, podGVR)
	}
	if lv.Filter != "ERROR|WARN" {
		t.Fatalf("LogView.Filter = %q, want %q", lv.Filter, "ERROR|WARN")
	}
	if len(effects) != 1 {
		t.Fatalf("effects len = %d, want 1", len(effects))
	}
	if eff, ok := effects[0].(EffectStreamLogs); !ok || eff.View.GVR != podGVR || eff.View.Filter != "ERROR|WARN" {
		t.Fatalf("effect = %#v, want EffectStreamLogs with GVR %q and Filter %q", effects[0], podGVR, "ERROR|WARN")
	}
}
