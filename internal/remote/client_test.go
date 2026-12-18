// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package remote_test

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/api/bosunv1"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/remote"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func boolPtr(v bool) *bool { return &v }

func initialPodStore(envFn func() workspace.Env) *workspace.Store {
	return workspace.NewStore(workspace.State{
		WorkspaceID: "default",
		Fleet: workspace.FleetSelection{
			Contexts: []string{"east", "west"},
			Primary:  "east",
		},
		Stack: []workspace.ViewState{
			workspace.TableView{
				GVR:       *client.PodGVR,
				Namespace: "prod",
			},
		},
		Drawer: workspace.DrawerSide,
	}, envFn)
}

func TestTranslateNavTargetTableAndOptions(t *testing.T) {
	cur := workspace.State{
		Fleet: workspace.FleetSelection{Contexts: []string{"east", "west"}, Primary: "east"},
		Stack: []workspace.ViewState{
			workspace.TableView{GVR: *client.PodGVR, Namespace: "prod"},
		},
	}

	t.Run("table with namespace all and options", func(t *testing.T) {
		cmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			View:       "deploy",
			Namespace:  "all",
			Filter:     "/api",
			FaultsOnly: boolPtr(true),
			SortColumn: "READY",
			SortAsc:    boolPtr(false),
			Wide:       boolPtr(true),
			Grouped:    boolPtr(true),
		}, cur)
		require.NoError(t, err)
		require.Len(t, cmds, 1)

		pv, ok := cmds[0].(workspace.PushView)
		require.True(t, ok)
		tv, ok := pv.View.(workspace.TableView)
		require.True(t, ok)
		assert.Equal(t, client.DpGVR.String(), tv.GVR.String())
		assert.Equal(t, client.NamespaceAll, tv.Namespace)
		assert.Equal(t, "api", tv.Filter)
		assert.True(t, tv.FaultsOnly)
		assert.Equal(t, "READY", tv.SortCol)
		assert.False(t, tv.SortAsc)
		assert.True(t, tv.Wide)
		assert.True(t, tv.Grouped)
	})

	t.Run("in-place filter clear_filter faults_only sort wide grouped", func(t *testing.T) {
		cmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			Filter:     "crashloop",
			FaultsOnly: boolPtr(true),
			SortColumn: "RESTARTS",
			Wide:       boolPtr(true),
			Grouped:    boolPtr(false),
		}, cur)
		require.NoError(t, err)
		require.Equal(t, []workspace.Command{
			workspace.SetFilter{Filter: "crashloop"},
			workspace.SetFaultsOnly{Enabled: true},
			workspace.SetSort{Column: "RESTARTS", Asc: true},
			workspace.SetWide{Enabled: true},
			workspace.SetGrouped{Enabled: false},
		}, cmds)

		clearCmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			ClearFilter: true,
			Filter:      "ignored-when-clear-set",
		}, cur)
		require.NoError(t, err)
		require.Equal(t, []workspace.Command{workspace.ClearFilter{}}, clearCmds)
	})

	t.Run("back and namespace aliases", func(t *testing.T) {
		cmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			Back:      true,
			Namespace: "all-namespaces",
		}, cur)
		require.NoError(t, err)
		require.Equal(t, []workspace.Command{
			workspace.PopView{},
			workspace.SetNamespace{Namespace: client.NamespaceAll},
		}, cmds)
	})

	t.Run("cluster and fleet expressions", func(t *testing.T) {
		cmds, err := remote.TranslateNavTarget(&agent.NavTarget{Cluster: "prod"}, cur)
		require.NoError(t, err)
		assert.Equal(t, []workspace.Command{
			workspace.SetFleet{Fleet: workspace.FleetSelection{Contexts: []string{"prod"}, Primary: "prod"}},
		}, cmds)

		cmds, err = remote.TranslateNavTarget(&agent.NavTarget{Cluster: "@a,b"}, cur)
		require.NoError(t, err)
		assert.Equal(t, []workspace.Command{
			workspace.SetFleet{Fleet: workspace.FleetSelection{Contexts: []string{"a", "b"}, Primary: "a"}},
		}, cmds)

		cmds, err = remote.TranslateNavTarget(&agent.NavTarget{Cluster: "+dev"}, cur)
		require.NoError(t, err)
		assert.Equal(t, []workspace.Command{
			workspace.SetFleet{Fleet: workspace.FleetSelection{Contexts: []string{"east", "west", "dev"}, Primary: "east"}},
		}, cmds)

		cmds, err = remote.TranslateNavTarget(&agent.NavTarget{Cluster: "-east"}, cur)
		require.NoError(t, err)
		assert.Equal(t, []workspace.Command{
			workspace.SetFleet{Fleet: workspace.FleetSelection{Contexts: []string{"west"}, Primary: "west"}},
		}, cmds)
	})

	t.Run("workload logs describe yaml", func(t *testing.T) {
		cmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			View:      "logs",
			Resource:  "deployment/api",
			Namespace: "payments",
			Filter:    "/timeout",
		}, cur)
		require.NoError(t, err)
		require.Len(t, cmds, 1)
		pv, ok := cmds[0].(workspace.PushView)
		require.True(t, ok)
		lv, ok := pv.View.(workspace.LogView)
		require.True(t, ok)
		assert.Equal(t, client.ResourceRef{Namespace: "payments", Name: "api"}, lv.Ref)
		assert.True(t, lv.Interleaved)
		assert.True(t, lv.Follow)
		assert.Equal(t, "timeout", lv.Filter)

		podLogCmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			View:     "logs",
			Resource: "pod/web-0",
		}, cur)
		require.NoError(t, err)
		require.Len(t, podLogCmds, 1)
		podLV := podLogCmds[0].(workspace.PushView).View.(workspace.LogView)
		assert.Equal(t, client.ResourceRef{Namespace: "prod", Name: "web-0"}, podLV.Ref)
		assert.False(t, podLV.Interleaved)

		descCmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			View:     "describe",
			Resource: "deployment/prod/api",
			Cluster:  "west",
		}, cur)
		require.NoError(t, err)
		require.Len(t, descCmds, 2)
		assert.Equal(t, workspace.SetFleet{Fleet: workspace.FleetSelection{Contexts: []string{"west"}, Primary: "west"}}, descCmds[0])
		dv := descCmds[1].(workspace.PushView).View.(workspace.DetailView)
		assert.Equal(t, workspace.DetailDescribe, dv.Kind)
		assert.Equal(t, client.ResourceRef{Cluster: "west", Namespace: "prod", Name: "api"}, dv.Ref)

		yamlCmds, err := remote.TranslateNavTarget(&agent.NavTarget{
			View:     "yaml",
			Resource: "node/worker-1",
		}, cur)
		require.NoError(t, err)
		require.Len(t, yamlCmds, 1)
		yv := yamlCmds[0].(workspace.PushView).View.(workspace.DetailView)
		assert.Equal(t, workspace.DetailYAML, yv.Kind)
		assert.Equal(t, client.ResourceRef{Name: "worker-1"}, yv.Ref)
	})

	t.Run("validation errors", func(t *testing.T) {
		_, err := remote.TranslateNavTarget(nil, cur)
		require.Error(t, err)

		_, err = remote.TranslateNavTarget(&agent.NavTarget{}, cur)
		require.Error(t, err)

		_, err = remote.TranslateNavTarget(&agent.NavTarget{Cluster: "-east,-west"}, cur)
		require.Error(t, err)
	})
}

func TestStoreNavigatorTransitionsAndCapabilityErrors(t *testing.T) {
	ctx := context.Background()
	env := workspace.Env{
		ReadOnlyContexts:  map[string]bool{"west": true},
		ReachableContexts: map[string]bool{"east": true, "west": true},
	}
	store := initialPodStore(func() workspace.Env { return env })
	nav := remote.NewStoreNavigator(store)

	// Root view cannot pop.
	err := nav.Navigate(ctx, &agent.NavTarget{Back: true})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrIllegalTransition)
	assert.Contains(t, err.Error(), "cannot pop the root view")

	// Table mutations succeed on TableView.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{
		Namespace:  "all",
		Filter:     "err",
		FaultsOnly: boolPtr(true),
		SortColumn: "STATUS",
		SortAsc:    boolPtr(false),
		Wide:       boolPtr(true),
		Grouped:    boolPtr(true),
	}))
	snap := store.Snapshot()
	tv, ok := snap.Top().(workspace.TableView)
	require.True(t, ok)
	assert.Equal(t, client.NamespaceAll, tv.Namespace)
	assert.Equal(t, "err", tv.Filter)
	assert.True(t, tv.FaultsOnly)
	assert.Equal(t, "STATUS", tv.SortCol)
	assert.False(t, tv.SortAsc)
	assert.True(t, tv.Wide)
	assert.True(t, tv.Grouped)

	// Clear filter works.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{ClearFilter: true}))
	snap = store.Snapshot()
	assert.Empty(t, snap.Top().(workspace.TableView).Filter)

	// Push workload logs and verify illegal table action is rejected on LogView.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{
		View:      "logs",
		Resource:  "deployment/api",
		Namespace: "prod",
	}))
	snap = store.Snapshot()
	lv, ok := snap.Top().(workspace.LogView)
	require.True(t, ok)
	assert.True(t, lv.Interleaved)
	assert.Equal(t, "prod", lv.Ref.Namespace)
	assert.Equal(t, "api", lv.Ref.Name)

	err = nav.Navigate(ctx, &agent.NavTarget{FaultsOnly: boolPtr(true)})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrIllegalTransition)
	assert.Contains(t, err.Error(), "not supported on log view")

	// Filter IS allowed on LogView.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{Filter: "panic"}))
	snap = store.Snapshot()
	assert.Equal(t, "panic", snap.Top().(workspace.LogView).Filter)

	// Back pops LogView back to TableView.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{Back: true}))
	snap = store.Snapshot()
	assert.Equal(t, workspace.ViewTable, snap.Top().ViewKind())

	// Push GPUView and verify filter/sort/namespace are rejected.
	require.NoError(t, nav.Navigate(ctx, &agent.NavTarget{View: "gpu"}))
	snap = store.Snapshot()
	assert.Equal(t, workspace.ViewGPU, snap.Top().ViewKind())

	err = nav.Navigate(ctx, &agent.NavTarget{Filter: "a100"})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrIllegalTransition)
	assert.Contains(t, err.Error(), "not supported on gpu view")

	// Switching to an unreachable cluster fails visibly.
	err = nav.Navigate(ctx, &agent.NavTarget{Cluster: "offline-cluster"})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrUnreachableCluster)

	// WorkspaceContext reflects the live GPUView and its denied capabilities.
	wsCtx := nav.WorkspaceContext(ctx)
	assert.Contains(t, wsCtx, "active view: gpu")
	assert.Contains(t, wsCtx, "legal workspace actions:")
	assert.Contains(t, wsCtx, "not supported on gpu view")
}

func TestFormatWorkspaceContext(t *testing.T) {
	st := workspace.State{
		Revision:    7,
		WorkspaceID: "ops",
		Fleet:       workspace.FleetSelection{Contexts: []string{"east", "west"}, Primary: "east"},
		Stack: []workspace.ViewState{
			workspace.TableView{
				GVR:         *client.PodGVR,
				Namespace:   "prod",
				Filter:      "crash",
				FaultsOnly:  true,
				SortCol:     "RESTARTS",
				SortAsc:     false,
				Wide:        true,
				Grouped:     true,
				SelectedRef: client.ResourceRef{Cluster: "west", Namespace: "prod", Name: "api-0"},
				MarkedRefs:  []client.ResourceRef{{Cluster: "east", Namespace: "prod", Name: "api-1"}},
			},
		},
		Drawer: workspace.DrawerSide,
	}
	env := workspace.Env{
		ReadOnlyContexts: map[string]bool{"west": true},
	}
	caps := workspace.Capabilities(st, env)

	got := remote.FormatWorkspaceContext(st, caps)
	assert.Contains(t, got, "workspace: ops (rev 7, stack depth 1, drawer side)")
	assert.Contains(t, got, "workspace fleet: east, west (primary: east)")
	assert.Contains(t, got, `active view: table v1/pods in namespace prod, filter "crash", faults_only=true, sort=RESTARTS:desc, wide=true, grouped=true`)
	assert.Contains(t, got, "selected row: prod/api-0@west")
	assert.Contains(t, got, "marked rows (1): prod/api-1@east")
	assert.Contains(t, got, "legal workspace actions:")
	assert.Contains(t, got, "faults_only")
	assert.Contains(t, got, "unavailable workspace actions:")
	assert.Contains(t, got, `cluster "west" is read-only`)
	assert.Contains(t, got, "cannot pop the root view from the stack")
}

func TestFormatProtoWorkspaceContext(t *testing.T) {
	assert.Empty(t, remote.FormatProtoWorkspaceContext(nil))

	pb := &bosunv1.WorkspaceState{
		Revision:    4,
		WorkspaceId: "default",
		Fleet:       &bosunv1.FleetSelection{Contexts: []string{"east"}, Primary: "east"},
		Stack: []*bosunv1.ViewState{
			{View: &bosunv1.ViewState_Detail{
				Detail: &bosunv1.DetailViewState{
					Kind: bosunv1.DetailKind_DETAIL_KIND_YAML,
					Ref:  &bosunv1.ResourceRef{Cluster: "east", Namespace: "prod", Name: "api"},
				},
			}},
		},
		Drawer: bosunv1.DrawerState_DRAWER_STATE_TAKEOVER,
		Capabilities: &bosunv1.CapabilitySet{
			Allowed: []bosunv1.Capability{
				bosunv1.Capability_CAPABILITY_PUSH_VIEW,
				bosunv1.Capability_CAPABILITY_SET_FLEET,
			},
			Denied: []*bosunv1.DeniedCapability{
				{Capability: bosunv1.Capability_CAPABILITY_FILTER, Reason: "not supported on detail view"},
				{Capability: bosunv1.Capability_CAPABILITY_POP_VIEW, Reason: "cannot pop the root view from the stack"},
			},
		},
	}

	got := remote.FormatProtoWorkspaceContext(pb)
	assert.Contains(t, got, "workspace: default (rev 4, stack depth 1, drawer takeover)")
	assert.Contains(t, got, "active view: detail (yaml) prod/api@east")
	assert.Contains(t, got, "legal workspace actions: push_view, set_fleet")
	assert.Contains(t, got, "unavailable workspace actions:")
	assert.Contains(t, got, "filter (not supported on detail view)")
	assert.Contains(t, got, "pop_view (cannot pop the root view from the stack)")
}

type fakeWorkspaceServer struct {
	bosunv1.UnimplementedWorkspaceServiceServer
	mu       sync.Mutex
	requests []*bosunv1.DispatchRequest
	state    *bosunv1.WorkspaceState
	failNext error
}

func (f *fakeWorkspaceServer) Dispatch(_ context.Context, req *bosunv1.DispatchRequest) (*bosunv1.DispatchResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	if f.failNext != nil {
		err := f.failNext
		f.failNext = nil
		return nil, err
	}
	if f.state == nil {
		f.state = &bosunv1.WorkspaceState{
			WorkspaceId: req.GetWorkspaceId(),
			Revision:    1,
		}
	} else {
		f.state.Revision++
	}
	return &bosunv1.DispatchResponse{State: f.state}, nil
}

func TestClientDialBufconnAndWorkspaceNavigator(t *testing.T) {
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	fake := &fakeWorkspaceServer{
		state: &bosunv1.WorkspaceState{
			WorkspaceId: "team-a",
			Revision:    2,
			Fleet:       &bosunv1.FleetSelection{Contexts: []string{"east"}, Primary: "east"},
			Stack: []*bosunv1.ViewState{
				{View: &bosunv1.ViewState_Table{
					Table: &bosunv1.TableViewState{Gvr: "v1/pods", Namespace: "prod"},
				}},
			},
		},
	}
	bosunv1.RegisterWorkspaceServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})

	c, err := remote.DialBufconn(func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	assert.NotNil(t, c.Conn())
	assert.NotNil(t, c.Fleet())
	assert.NotNil(t, c.Workspace())
	assert.NotNil(t, c.Terminal())
	assert.NotNil(t, c.Agent())

	nav := remote.NewWorkspaceNavigator(c.Workspace(), "team-a")
	err = nav.Navigate(context.Background(), &agent.NavTarget{
		Cluster:    "east,west",
		View:       "pods",
		Namespace:  "all",
		FaultsOnly: boolPtr(true),
	})
	require.NoError(t, err)

	fake.mu.Lock()
	require.Len(t, fake.requests, 2)
	assert.Equal(t, "team-a", fake.requests[0].GetWorkspaceId())
	assert.Equal(t, []string{"east", "west"}, fake.requests[0].GetCommand().GetSetFleet().GetSelection().GetContexts())
	tv := fake.requests[1].GetCommand().GetPushView().GetView().GetTable()
	require.NotNil(t, tv)
	assert.Equal(t, "v1/pods", tv.GetGvr())
	assert.Equal(t, "all", tv.GetNamespace())
	assert.True(t, tv.GetFaultsOnly())
	fake.mu.Unlock()

	require.NotNil(t, nav.LastState())
	assert.Equal(t, uint64(4), nav.LastState().GetRevision())
	assert.Contains(t, nav.WorkspaceContext(context.Background()), "workspace: team-a")

	// Server error propagates cleanly.
	fake.mu.Lock()
	fake.failNext = status.Error(codes.FailedPrecondition, "illegal transition")
	fake.mu.Unlock()
	err = nav.Navigate(context.Background(), &agent.NavTarget{Back: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "illegal transition")
}

func TestClientDialUnix(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "bosun.sock")
	lis, err := net.Listen("unix", sock)
	require.NoError(t, err)

	srv := grpc.NewServer()
	fake := &fakeWorkspaceServer{}
	bosunv1.RegisterWorkspaceServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})

	c, err := remote.DialUnix(sock)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	nav := remote.NewWorkspaceNavigator(c.Workspace(), "")
	require.NoError(t, nav.Navigate(context.Background(), &agent.NavTarget{Filter: "oom"}))

	fake.mu.Lock()
	require.Len(t, fake.requests, 1)
	assert.Equal(t, "default", fake.requests[0].GetWorkspaceId())
	assert.Equal(t, "oom", fake.requests[0].GetCommand().GetSetFilter().GetFilter())
	fake.mu.Unlock()
}

func TestClientDialValidation(t *testing.T) {
	_, err := remote.NewClient(nil)
	require.Error(t, err)

	_, err = remote.DialUnix("   ")
	require.Error(t, err)

	_, err = remote.DialBufconn(nil)
	require.Error(t, err)
}

func TestTranslateDetailAndLogGVRAndOpenLogsFilter(t *testing.T) {
	cur := workspace.State{
		Stack: []workspace.ViewState{
			workspace.TableView{GVR: *client.PodGVR, Namespace: "prod"},
		},
	}

	// Describe deployment carries GVR through TranslateNavTarget -> proto -> WorkspaceStateFromProto.
	cmds, err := remote.TranslateNavTarget(&agent.NavTarget{
		View:     "describe",
		Resource: "deployment/prod/api",
		Cluster:  "east",
	}, cur)
	require.NoError(t, err)
	require.Len(t, cmds, 2)
	pushDetail, ok := cmds[1].(workspace.PushView)
	require.True(t, ok)
	dv, ok := pushDetail.View.(workspace.DetailView)
	require.True(t, ok)
	assert.Equal(t, *client.DpGVR, dv.GVR)
	assert.Equal(t, "east", dv.Ref.Cluster)

	pbView, err := remote.ViewStateToProto(dv)
	require.NoError(t, err)
	roundTrip := remote.WorkspaceStateFromProto(&bosunv1.WorkspaceState{
		Stack: []*bosunv1.ViewState{pbView},
	})
	rtDV, ok := roundTrip.Top().(workspace.DetailView)
	require.True(t, ok)
	assert.Equal(t, *client.DpGVR, rtDV.GVR)
	assert.Equal(t, "east", rtDV.Ref.Cluster)

	// Logs on statefulset carries GVR + filter.
	cmds, err = remote.TranslateNavTarget(&agent.NavTarget{
		View:     "logs",
		Resource: "statefulset/prod/db",
		Filter:   "ERROR",
	}, cur)
	require.NoError(t, err)
	require.Len(t, cmds, 1)
	pushLog, ok := cmds[0].(workspace.PushView)
	require.True(t, ok)
	lv, ok := pushLog.View.(workspace.LogView)
	require.True(t, ok)
	assert.Equal(t, *client.StsGVR, lv.GVR)
	assert.Equal(t, "ERROR", lv.Filter)

	pbLog, err := remote.ViewStateToProto(lv)
	require.NoError(t, err)
	roundTripLog := remote.WorkspaceStateFromProto(&bosunv1.WorkspaceState{
		Stack: []*bosunv1.ViewState{pbLog},
	})
	rtLV, ok := roundTripLog.Top().(workspace.LogView)
	require.True(t, ok)
	assert.Equal(t, *client.StsGVR, rtLV.GVR)
	assert.Equal(t, "ERROR", rtLV.Filter)

	// OpenLogs without resource propagates Filter into OpenLogsCommand.
	cmds, err = remote.TranslateNavTarget(&agent.NavTarget{
		View:   "logs",
		Filter: "timeout",
	}, cur)
	require.NoError(t, err)
	require.Len(t, cmds, 1)
	openLogs, ok := cmds[0].(workspace.OpenLogs)
	require.True(t, ok)
	assert.Equal(t, "timeout", openLogs.Filter)

	pbCmd, err := remote.CommandToProto(openLogs)
	require.NoError(t, err)
	assert.Equal(t, "timeout", pbCmd.GetOpenLogs().GetFilter())
}

func TestCapabilitySetFromProtoAllCapabilities(t *testing.T) {
	pbCaps := &bosunv1.CapabilitySet{
		Allowed: []bosunv1.Capability{
			bosunv1.Capability_CAPABILITY_PUSH_VIEW,
			bosunv1.Capability_CAPABILITY_CLEAR_FILTER,
			bosunv1.Capability_CAPABILITY_CLEAR_MARKS,
			bosunv1.Capability_CAPABILITY_SET_DRAWER,
			bosunv1.Capability_CAPABILITY_SELECT_AGENT,
		},
		Denied: []*bosunv1.DeniedCapability{
			{
				Capability: bosunv1.Capability_CAPABILITY_FAULTS_ONLY,
				Reason:     "not supported on log view",
			},
		},
	}

	cs := remote.CapabilitySetFromProto(pbCaps)
	assert.True(t, cs.Has(workspace.CapPushView))
	assert.True(t, cs.Has(workspace.CapClearFilter))
	assert.True(t, cs.Has(workspace.CapClearMarks))
	assert.True(t, cs.Has(workspace.CapSetDrawer))
	assert.True(t, cs.Has(workspace.CapSelectAgent))
	assert.False(t, cs.Has(workspace.CapFaultsOnly))
	assert.Equal(t, "not supported on log view", cs.DenyReason(workspace.CapFaultsOnly))

	ctxText := remote.FormatProtoWorkspaceContext(&bosunv1.WorkspaceState{
		WorkspaceId:  "default",
		Capabilities: pbCaps,
	})
	assert.Contains(t, ctxText, string(workspace.CapClearFilter))
	assert.Contains(t, ctxText, string(workspace.CapClearMarks))
	assert.Contains(t, ctxText, string(workspace.CapSetDrawer))
	assert.Contains(t, ctxText, string(workspace.CapSelectAgent))
}

