// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/fraser-isbester/bosun/internal/watch"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type filterTrackView struct {
	*fakeView
	filters []string
}

func (f *filterTrackView) SetFilter(s string, _ bool) {
	f.filters = append(f.filters, s)
}

func runNavSync(t *testing.T, e *wireEnv, target *agent.NavTarget) error {
	t.Helper()
	errCh := make(chan error, 1)
	go func() {
		errCh <- e.app.Navigate(context.Background(), target)
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case f := <-e.pump.ch:
			f()
		case err := <-errCh:
			return err
		case <-timer.C:
			t.Fatal("timed out waiting for Navigate")
		}
	}
}

func TestAppNavigateValidation(t *testing.T) {
	e := newWireEnv(t, true)
	require.Error(t, e.app.Navigate(context.Background(), nil))
	require.Error(t, e.app.Navigate(context.Background(), &agent.NavTarget{}))
}

func TestAppNavigateBackAndFilterPreserveFocus(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.size(160, 40)

	v1 := &filterTrackView{fakeView: &fakeView{Box: tview.NewBox(), name: "pods"}}
	v2 := &filterTrackView{fakeView: &fakeView{Box: tview.NewBox(), name: "deploy"}}
	e.app.Content.Push(v1)
	e.app.Content.Push(v2)

	e.app.showAgent(true)
	require.True(t, e.app.agentFocused(), "agent panel should be focused before navigation")

	// Set filter on current view.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{Filter: "error"}))
	assert.Equal(t, []string{"error"}, v2.filters)
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after filter")

	// Clear filter on current view.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{ClearFilter: true}))
	assert.Equal(t, []string{"error", ""}, v2.filters)
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after clear_filter")

	// Go back pops v2 and returns to v1 while keeping focus in the agent panel.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{Back: true}))
	assert.Same(t, v1, e.app.Content.Top())
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after back")
}

type tableTrackView struct {
	*fakeView
	tbl *Table
}

func (v *tableTrackView) GetTable() *Table { return v.tbl }

func TestAppNavigateSortWideAndGrouped(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.size(160, 40)

	tbl := NewTable(client.PodGVR)
	tbl.app = e.app
	e.app.Content.Push(&tableTrackView{
		fakeView: &fakeView{Box: tview.NewBox(), name: "pods"},
		tbl:      tbl,
	})

	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())

	desc := false
	wideOn := true
	groupedOff := false
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		SortColumn: "AGE",
		SortAsc:    &desc,
		Wide:       &wideOn,
		Grouped:    &groupedOff,
	}))

	assert.Equal(t, "AGE", tbl.SortCol().Name)
	assert.False(t, tbl.SortCol().ASC)
	assert.True(t, tbl.Wide())
	assert.Equal(t, groupOff, e.app.groupPick.v.Load())
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after sort/wide/grouped")

	wideOff := false
	groupedOn := true
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		Wide:    &wideOff,
		Grouped: &groupedOn,
	}))
	assert.False(t, tbl.Wide())
	assert.Equal(t, groupOn, e.app.groupPick.v.Load())
	assert.True(t, e.app.agentFocused())
}

type nsTrackView struct {
	ResourceViewer
	switched []string
}

func (*nsTrackView) Name() string                { return "pods" }
func (*nsTrackView) Start()                      {}
func (*nsTrackView) Stop()                       {}
func (v *nsTrackView) SwitchNamespace(ns string) { v.switched = append(v.switched, ns) }

func TestAppNavigateNamespaceAll(t *testing.T) {
	for _, raw := range []string{"all", "ALL", "-", "*", "all-namespaces"} {
		t.Run(raw, func(t *testing.T) {
			assert.Equal(t, client.NamespaceAll, normalizeNavNamespace(raw))
		})
	}
	assert.Equal(t, "prod", normalizeNavNamespace(" prod "))
	assert.Equal(t, "", normalizeNavNamespace("   "))

	e := newWireEnv(t, true)
	e.open()
	e.size(160, 40)

	v := &nsTrackView{ResourceViewer: NewBrowser(client.PodGVR)}
	e.app.Content.Push(v)
	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())

	for _, raw := range []string{"all", "-", "*"} {
		require.NoError(t, runNavSync(t, e, &agent.NavTarget{Namespace: raw}))
		assert.True(t, e.app.agentFocused(), "agent panel should keep focus after namespace switch")
	}
	assert.Equal(t, []string{client.NamespaceAll, client.NamespaceAll, client.NamespaceAll}, v.switched)
}

func TestAppNavigateFaultsOnly(t *testing.T) {
	e := newWireEnv(t, true)
	e.open()
	e.size(160, 40)

	tbl := NewTable(client.PodGVR)
	tbl.app = e.app
	e.app.Content.Push(&tableTrackView{
		fakeView: &fakeView{Box: tview.NewBox(), name: "pods"},
		tbl:      tbl,
	})

	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())
	assert.False(t, tbl.Toast())

	on := true
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{FaultsOnly: &on}))
	assert.True(t, tbl.Toast())
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after faults_only=true")

	off := false
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{FaultsOnly: &off}))
	assert.False(t, tbl.Toast())
	assert.True(t, e.app.agentFocused(), "agent panel should keep focus after faults_only=false")
}

func TestParseNavResource(t *testing.T) {
	e := newWireEnv(t, true)

	tests := []struct {
		name     string
		resource string
		ns       string
		wantGVR  *client.GVR
		wantPath string
		wantErr  string
	}{
		{
			name:     "kind/name with explicit namespace",
			resource: "deployment/account-linking",
			ns:       "prod",
			wantGVR:  client.DpGVR,
			wantPath: "prod/account-linking",
		},
		{
			name:     "kind alias/name",
			resource: "sts/db",
			ns:       "data",
			wantGVR:  client.StsGVR,
			wantPath: "data/db",
		},
		{
			name:     "kind/ns/name",
			resource: "ds/kube-system/fluentd",
			wantGVR:  client.DsGVR,
			wantPath: "kube-system/fluentd",
		},
		{
			name:     "ns/name defaults to pod",
			resource: "prod/api-0",
			wantGVR:  client.PodGVR,
			wantPath: "prod/api-0",
		},
		{
			name:     "name only defaults to pod and default ns",
			resource: "api-0",
			wantGVR:  client.PodGVR,
			wantPath: "default/api-0",
		},
		{
			name:     "cluster-scoped node ignores namespace",
			resource: "node/worker-1",
			ns:       "prod",
			wantGVR:  client.NodeGVR,
			wantPath: "worker-1",
		},
		{
			name:     "empty resource errors",
			resource: "",
			wantErr:  "resource is required",
		},
		{
			name:     "unknown kind in 3-part errors",
			resource: "bogus/prod/foo",
			wantErr:  `unknown resource kind "bogus"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gvr, path, err := e.app.parseNavResource(tc.resource, tc.ns)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantGVR, gvr)
			assert.Equal(t, tc.wantPath, path)
		})
	}
}

func TestAppNavigateDetailViews(t *testing.T) {
	c := fakecluster.New(t, fakecluster.Options{Name: "nav-test"})
	kc := fakecluster.Kubeconfig(t, c)
	kcfg := fakecluster.Config(t, kc, "nav-test")
	conn, err := client.NewConnection(kcfg, slog.Default())
	require.NoError(t, err)

	e := newWireEnv(t, true)
	e.app.factory = watch.NewFactory(conn)
	t.Cleanup(func() {
		e.app.Content.Clear()
		e.app.factory.Terminate()
	})
	e.open()
	e.size(160, 40)
	e.app.showAgent(true)
	require.True(t, e.app.agentFocused())

	// Missing resource with no selected row returns a clear Workspace FSM error.
	err = runNavSync(t, e, &agent.NavTarget{View: "logs"})
	require.Error(t, err)
	assert.ErrorIs(t, err, workspace.ErrInvalidTarget)

	// Interleaved deployment logs opens a *Log component on the main pane.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		View:      "logs",
		Resource:  "deployment/account-linking",
		Namespace: "prod",
	}))
	lv, ok := e.app.Content.Top().(*Log)
	require.True(t, ok, "expected *Log on top of Content, got %T", e.app.Content.Top())
	assert.Equal(t, "prod/account-linking", lv.model.GetPath())
	assert.True(t, e.app.agentFocused())

	// Describe opens a *LiveView with name Describe.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		View:      "describe",
		Resource:  "deploy/account-linking",
		Namespace: "prod",
	}))
	dv, ok := e.app.Content.Top().(*LiveView)
	require.True(t, ok, "expected *LiveView for describe, got %T", e.app.Content.Top())
	assert.Equal(t, "Describe", dv.Name())
	assert.True(t, e.app.agentFocused())

	// YAML opens a *LiveView with name YAML.
	require.NoError(t, runNavSync(t, e, &agent.NavTarget{
		View:     "yaml",
		Resource: "svc/prod/api",
	}))
	yv, ok := e.app.Content.Top().(*LiveView)
	require.True(t, ok, "expected *LiveView for yaml, got %T", e.app.Content.Top())
	assert.Equal(t, yamlAction, yv.Name())
	assert.True(t, e.app.agentFocused())
}
