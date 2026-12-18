// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"testing"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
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
	e.pump.run(t)
	return <-errCh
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

func (*nsTrackView) Name() string               { return "pods" }
func (*nsTrackView) Start()                     {}
func (*nsTrackView) Stop()                      {}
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
