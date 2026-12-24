// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/dao"
	"github.com/fraser-isbester/scry/internal/fakecluster"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/watch"
	"github.com/fraser-isbester/scry/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func attachFakeCluster(t *testing.T, e *wireEnv, name string) {
	t.Helper()
	c := fakecluster.New(t, fakecluster.Options{Name: name})
	kc := fakecluster.Kubeconfig(t, c)
	kcfg := fakecluster.Config(t, kc, name)
	conn, err := client.NewConnection(kcfg, slog.Default())
	require.NoError(t, err)

	e.app.Config.SetConnection(conn)
	e.app.factory = watch.NewFactory(conn)
	t.Cleanup(func() {
		e.app.Content.Clear()
		e.app.factory.Terminate()
	})
}

func pumpUntil(t *testing.T, e *wireEnv, desc string, cond func() bool) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		if cond() {
			return
		}
		select {
		case f := <-e.pump.ch:
			f()
		case <-ticker.C:
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", desc)
		}
	}
}

func TestWorkspaceStoreLocalDispatchProjection(t *testing.T) {
	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "ws-local")
	e.open()
	e.size(160, 40)
	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())

	store := e.app.WorkspaceStore()
	require.NotNil(t, store)
	assert.True(t, e.app.WorkspaceCapabilities().Has(workspace.CapFaultsOnly))

	// Dispatch pods table with all namespaces and faults_only=true directly on WorkspaceStore.
	next, _, err := store.Dispatch(workspace.PushView{
		View: workspace.TableView{
			GVR:        *client.PodGVR,
			Namespace:  client.NamespaceAll,
			FaultsOnly: true,
			Filter:     "api",
		},
	})
	require.NoError(t, err)

	e.app.applyWorkspaceState(next)
	e.pump.run(t)

	tbl := topTable(e.app.Content.Top())
	require.NotNil(t, tbl, "expected table view on top of Content, got %T", e.app.Content.Top())
	assert.Equal(t, client.PodGVR.String(), tbl.GVR().String())
	assert.True(t, tbl.Toast())
	assert.Equal(t, client.CleanseNamespace(client.NamespaceAll), tbl.GetModel().GetNamespace())
	assert.True(t, e.app.agentFocused(), "agent panel should preserve focus after table projection")

	// Dispatch interleaved deployment logs and project onto TUI.
	next, _, err = store.Dispatch(workspace.PushView{
		View: workspace.LogView{
			Ref:         client.ResourceRef{Namespace: "prod", Name: "web"},
			Interleaved: true,
			Follow:      true,
		},
	})
	require.NoError(t, err)

	e.app.applyWorkspaceState(next)
	e.pump.run(t)

	lv, ok := e.app.Content.Top().(*Log)
	require.True(t, ok, "expected *Log on top of Content, got %T", e.app.Content.Top())
	assert.Equal(t, "prod/web", lv.model.GetPath())
	assert.True(t, e.app.agentFocused(), "agent panel should preserve focus after log projection")
	assert.False(t, e.app.WorkspaceCapabilities().Has(workspace.CapFaultsOnly))
	assert.True(t, e.app.WorkspaceCapabilities().Has(workspace.CapFilter))

	// Pop back to the pods table view.
	next, _, err = store.Dispatch(workspace.PopView{})
	require.NoError(t, err)

	e.app.applyWorkspaceState(next)
	e.pump.run(t)

	tbl = topTable(e.app.Content.Top())
	require.NotNil(t, tbl, "expected table view after PopView, got %T", e.app.Content.Top())
	assert.True(t, e.app.agentFocused(), "agent panel should preserve focus after pop projection")
}

func TestWorkspaceRemoteDetachedAgentControl(t *testing.T) {
	srv, err := server.New(server.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = srv.Close() })

	lis := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() { _ = lis.Close() })
	go func() { _ = srv.Serve(lis) }()

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}

	tuiClient, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tuiClient.Close() })

	agentClient, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = agentClient.Close() })

	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "ws-remote")
	e.open()
	e.size(160, 40)
	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())

	stop := e.app.AttachRemote(tuiClient, "default")
	t.Cleanup(stop)

	// Wait for the initial WatchWorkspace snapshot to project onto the TUI.
	pumpUntil(t, e, "initial remote workspace projection", func() bool {
		return topTable(e.app.Content.Top()) != nil
	})
	assert.True(t, e.app.agentFocused())

	// A completely separate, detached agent drives the workspace over gRPC.
	detachedAgent := remote.NewWorkspaceNavigator(agentClient.Workspace(), "default")
	ctx := context.Background()

	faultsOn := true
	require.NoError(t, detachedAgent.Navigate(ctx, &agent.NavTarget{
		View:       "pods",
		Namespace:  "all",
		FaultsOnly: &faultsOn,
	}))

	pumpUntil(t, e, "remote pods faults_only projection", func() bool {
		tbl := topTable(e.app.Content.Top())
		return tbl != nil &&
			tbl.GVR().String() == client.PodGVR.String() &&
			tbl.Toast() &&
			tbl.GetModel().GetNamespace() == client.CleanseNamespace(client.NamespaceAll)
	})
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus during remote pods projection")

	// Detached agent opens interleaved logs on deployment/web.
	require.NoError(t, detachedAgent.Navigate(ctx, &agent.NavTarget{
		View:      "logs",
		Resource:  "deployment/web",
		Namespace: "prod",
	}))

	pumpUntil(t, e, "remote deployment/web log projection", func() bool {
		lv, ok := e.app.Content.Top().(*Log)
		return ok && lv.model.GetPath() == "prod/web"
	})
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus during remote log projection")

	// Capabilities and <scry> WorkspaceContext reflect the live remote LogView.
	assert.False(t, e.app.WorkspaceCapabilities().Has(workspace.CapFaultsOnly))
	assert.True(t, e.app.WorkspaceCapabilities().Has(workspace.CapFilter))

	wsCtx := e.app.agentDeps().WorkspaceContext(ctx)
	assert.Contains(t, wsCtx, "view: log")
	assert.Contains(t, wsCtx, "prod/web")
	assert.Contains(t, wsCtx, "faults_only")
	assert.Contains(t, wsCtx, "not supported on log view")

	// App.Navigate routes through the remote gRPC client and rejects illegal transitions.
	err = e.app.Navigate(ctx, &agent.NavTarget{FaultsOnly: &faultsOn})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestWorkspaceContextCapabilitiesAndIllegalTransitions(t *testing.T) {
	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "ws-caps")
	e.open()
	e.size(160, 40)
	e.app.showAgent(true)

	ctx := context.Background()
	deps := e.app.agentDeps()
	require.NotNil(t, deps.WorkspaceContext)

	// On initial TableView, table capabilities are advertised as legal.
	initialCtx := deps.WorkspaceContext(ctx)
	assert.Contains(t, initialCtx, "view: table")
	assert.Contains(t, initialCtx, "legal workspace actions:")
	assert.Contains(t, initialCtx, "faults_only")
	assert.Contains(t, initialCtx, "sort")

	// Navigate to LogView on deployment/web.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		View:      "logs",
		Resource:  "deployment/web",
		Namespace: "prod",
	}))
	lv, ok := e.app.Content.Top().(*Log)
	require.True(t, ok)
	assert.Equal(t, "prod/web", lv.model.GetPath())

	// <scry> WorkspaceContext now advertises LogView capabilities and denies faults_only.
	logCtx := deps.WorkspaceContext(ctx)
	assert.Contains(t, logCtx, "view: log")
	assert.Contains(t, logCtx, "prod/web")
	assert.Contains(t, logCtx, "unavailable workspace actions:")
	assert.Contains(t, logCtx, "faults_only")
	assert.Contains(t, logCtx, "not supported on log view")

	// Attempting faults_only on LogView is rejected by the Workspace FSM.
	faultsOn := true
	err := runNavSync(t, e, &agent.NavTarget{FaultsOnly: &faultsOn})
	require.ErrorIs(t, err, workspace.ErrIllegalTransition)
	assert.Contains(t, err.Error(), "not supported on log view")

	// Legal LogView filter transition succeeds and stays on *Log.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{Filter: "timeout"}))
	_, ok = e.app.Content.Top().(*Log)
	assert.True(t, ok)
	assert.True(t, e.app.agentFocused())
}

func TestWorkspaceCrossClusterDetailAndLogPreserveClusterAndGVR(t *testing.T) {
	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "prod-us")
	e.open()
	e.size(160, 40)

	// Project DetailView with cluster-qualified Ref and explicit Deployment GVR
	// even while the stack below is Pods.
	ref := client.NewResourceRef("prod-eu", "payments/api")
	st := workspace.State{
		Revision: 2,
		Stack: []workspace.ViewState{
			workspace.TableView{GVR: *client.PodGVR, Namespace: "payments"},
			workspace.DetailView{Kind: workspace.DetailDescribe, Ref: ref, GVR: *client.DpGVR},
		},
	}
	e.app.applyWorkspaceState(st)
	e.pump.run(t)

	lv, ok := e.app.Content.Top().(*LiveView)
	require.True(t, ok, "expected *LiveView, got %T", e.app.Content.Top())
	assert.Equal(t, ref.String(), lv.model.GetPath(), "DetailView must preserve Ref.Cluster via Ref.String()")
	assert.Equal(t, client.DpGVR.String(), lv.model.GVR().String(), "DetailView must honor explicit GVR")

	// Project LogView with cluster-qualified Ref and explicit StatefulSet GVR.
	logRef := client.NewResourceRef("prod-eu", "payments/db")
	stLog := workspace.State{
		Revision: 3,
		Stack: []workspace.ViewState{
			workspace.TableView{GVR: *client.PodGVR, Namespace: "payments"},
			workspace.LogView{Ref: logRef, GVR: *client.StsGVR, Interleaved: true, Follow: true},
		},
	}
	e.app.applyWorkspaceState(stLog)
	e.pump.run(t)

	logComp, ok := e.app.Content.Top().(*Log)
	require.True(t, ok, "expected *Log, got %T", e.app.Content.Top())
	assert.Equal(t, logRef.Path(), logComp.model.GetPath(), "LogView must pass plain ns/name path to TailLogs")
	assert.Equal(t, client.StsGVR.String(), logComp.model.GVR().String(), "LogView must honor explicit GVR")
}

func TestWorkspaceStartupViewPreservedAndManualSync(t *testing.T) {
	srv, err := server.New(server.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = srv.Close() })

	lis := bufconn.Listen(1024 * 1024)
	t.Cleanup(func() { _ = lis.Close() })
	go func() { _ = srv.Serve(lis) }()

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		return lis.DialContext(ctx)
	}

	tuiClient, err := remote.DialBufconn(dialer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tuiClient.Close() })

	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "ws-startup")
	e.open()
	e.size(160, 40)

	// Mount a startup view (Deployments) BEFORE AttachRemote.
	require.NoError(t, dao.MetaFor(e.app.factory).LoadResources(e.app.factory))
	require.NoError(t, e.app.inject(NewBrowser(client.DpGVR), true))

	stop := e.app.AttachRemote(tuiClient, "default")
	t.Cleanup(stop)

	// Wait for the server workspace to receive the seeded Deployments view
	// without overwriting the TUI's startup view with default Pods.
	pumpUntil(t, e, "server seeded with startup Deployments view", func() bool {
		last := e.app.remoteNav.LastState()
		if last == nil {
			return false
		}
		dom := remote.WorkspaceStateFromProto(last)
		tv, ok := dom.Top().(workspace.TableView)
		return ok && tv.GVR.String() == client.DpGVR.String()
	})

	// TUI startup view must still be Deployments.
	tbl := topTable(e.app.Content.Top())
	require.NotNil(t, tbl)
	assert.Equal(t, client.DpGVR.String(), tbl.GVR().String())

	// Manual faults-only toggle syncs to server without echo loop.
	tbl.toggleFaultCmd(nil)
	pumpUntil(t, e, "server reflects manual faults_only=true", func() bool {
		last := e.app.remoteNav.LastState()
		if last == nil {
			return false
		}
		dom := remote.WorkspaceStateFromProto(last)
		tv, ok := dom.Top().(workspace.TableView)
		return ok && tv.FaultsOnly
	})
	assert.True(t, tbl.Toast())
}

func TestProjectLogViewUsesPlainPathAndCluster(t *testing.T) {
	e := newWireEnv(t, true)
	attachFakeCluster(t, e, "kind-c1")
	e.open()
	e.size(160, 40)

	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		View:      "logs",
		Cluster:   "kind-c1",
		Resource:  "deployment/hello",
		Namespace: "fun-demo",
	}))
	lv, ok := e.app.Content.Top().(*Log)
	require.True(t, ok)
	assert.Equal(t, "fun-demo/hello", lv.model.GetPath())
}

// The first snapshot of a fresh server workspace is of revision 0, and may
// reach the UI after the acknowledgment of what the TUI pushed since.
func TestProjectWorkspaceStateIgnoresALateFirstSnapshot(t *testing.T) {
	pods := func(rev uint64, grouped bool) workspace.State {
		return workspace.State{
			Revision: rev,
			Stack:    []workspace.ViewState{workspace.TableView{GVR: *client.PodGVR, Namespace: "default", Grouped: grouped}},
		}
	}

	for name, ackedRev := range map[string]uint64{"acknowledged": 2, "projected only": 0} {
		t.Run(name, func(t *testing.T) {
			a := newRouteEnv(t).app
			a.setGrouping(true)
			acked := pods(2, true)
			a.markProjected(&acked)
			a.localAckedRev = ackedRev

			require.NoError(t, a.projectWorkspaceState(pods(0, false), nil))

			assert.True(t, a.grouping(), "the server's default is not the user's choice")
			assert.Equal(t, uint64(2), a.lastProjectedRev)
		})
	}
}
