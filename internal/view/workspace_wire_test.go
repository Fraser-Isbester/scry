// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/fraser-isbester/bosun/internal/remote"
	"github.com/fraser-isbester/bosun/internal/server"
	"github.com/fraser-isbester/bosun/internal/watch"
	"github.com/fraser-isbester/bosun/internal/workspace"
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

	// Capabilities and <bosun> WorkspaceContext reflect the live remote LogView.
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

	// <bosun> WorkspaceContext now advertises LogView capabilities and denies faults_only.
	logCtx := deps.WorkspaceContext(ctx)
	assert.Contains(t, logCtx, "view: log")
	assert.Contains(t, logCtx, "prod/web")
	assert.Contains(t, logCtx, "unavailable workspace actions:")
	assert.Contains(t, logCtx, "faults_only")
	assert.Contains(t, logCtx, "not supported on log view")

	// Attempting faults_only on LogView is rejected by the Workspace FSM.
	faultsOn := true
	err := runNavSync(t, e, &agent.NavTarget{FaultsOnly: &faultsOn})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrIllegalTransition)
	assert.Contains(t, err.Error(), "not supported on log view")

	// Legal LogView filter transition succeeds and stays on *Log.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{Filter: "timeout"}))
	_, ok = e.app.Content.Top().(*Log)
	assert.True(t, ok)
	assert.True(t, e.app.agentFocused())
}
