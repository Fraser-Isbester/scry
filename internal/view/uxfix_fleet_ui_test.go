// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model1"
	"github.com/fraser-isbester/bosun/internal/render"
	"github.com/fraser-isbester/bosun/internal/workspace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBrowserNilMetaNameGuard(t *testing.T) {
	var nilBrowser *Browser
	assert.Equal(t, "", nilBrowser.Name())
	assert.Empty(t, nilBrowser.Aliases())

	uninit := NewBrowser(client.PodGVR).(*Browser)
	assert.Equal(t, "pods", uninit.Name(), "uninitialized Browser falls back to GVR resource name")
	assert.Empty(t, uninit.Aliases())

	// Injecting a Browser for an unknown GVR fails Init with b.meta == nil and
	// must not panic when inject logs c.Name() or when projected via workspace.
	e := newFleetApp(t, false, "alpha")
	a := e.app
	unknown := client.NewGVR("example.invalid/v1/widgets")
	err := a.projectTableView(workspace.TableView{GVR: *unknown, Namespace: client.NamespaceAll}, workspace.State{}, false, true, nil)
	require.Error(t, err)
}

func TestBrowserToggleFaultsFlashAndTitle(t *testing.T) {
	e := newFleetApp(t, false, "alpha")
	a := e.app
	require.NoError(t, dao.MetaFor(a.factory).LoadResources(a.factory))
	b := NewBrowser(client.PodGVR).(*Browser)
	ctx := context.WithValue(context.Background(), internal.KeyApp, a)
	require.NoError(t, b.Init(ctx))

	// Drain any messages queued during Init.
	for len(a.Flash().Channel()) > 0 {
		<-a.Flash().Channel()
	}

	act, ok := b.Actions().Get(tcell.KeyCtrlZ)
	require.True(t, ok, "Ctrl-Z bound on Browser")

	act.Action(tcell.NewEventKey(tcell.KeyCtrlZ, 0, tcell.ModNone))
	assert.True(t, b.Toast())
	assert.Contains(t, b.GetTitle(), tview.Escape("[faults]"))
	assert.Equal(t, "Faults only: on", (<-a.Flash().Channel()).Text)

	act.Action(tcell.NewEventKey(tcell.KeyCtrlZ, 0, tcell.ModNone))
	assert.False(t, b.Toast())
	assert.NotContains(t, b.GetTitle(), "[faults")
	assert.Equal(t, "Faults only: off", (<-a.Flash().Channel()).Text)
}

func TestFleetHeaderRefreshOnDialAndHealthChange(t *testing.T) {
	e := newFleetApp(t, false, "alpha", "beta")
	a := e.app

	var refreshes atomic.Int32
	a.headerRefreshFn = func() {
		refreshes.Add(1)
	}

	// Expanding the fleet to include beta dials beta in the background and must
	// refresh the header again once beta activates / dialing completes.
	require.NoError(t, a.setFleet(config.FleetSelection{
		Contexts: []string{"alpha", "beta"},
		Current:  "alpha",
	}))
	eventually(t, "beta dialed and header refreshed after readiness", func() bool {
		s, ok := a.fleet.Get("beta")
		return ok && s.Health() == fleet.Live && refreshes.Load() >= 2
	})

	// Health transitions observed by checkSession also trigger an immediate header refresh.
	before := refreshes.Load()
	e.clusters["beta"].SetReachable(false)
	for range int(a.Config.Bosun.MaxConnRetry) + 1 {
		a.checkFleet(t.Context())
	}
	assert.Greater(t, refreshes.Load(), before, "header refreshed when beta went offline")

	before = refreshes.Load()
	e.clusters["beta"].SetReachable(true)
	a.checkFleet(t.Context())
	assert.Greater(t, refreshes.Load(), before, "header refreshed when beta recovered")
}

func TestGPUFirstEmptyPaintRendersHeaders(t *testing.T) {
	g := NewGPU(client.GpuGVR).(*GPU)
	b, ok := g.ResourceViewer.(*Browser)
	require.True(t, ok)
	assert.True(t, b.paintFirstEmpty, "GPU view opts into painting headers on first empty render")

	// Verify GPU header renders non-empty columns even with 0 rows.
	var r render.GPU
	hdr := r.Header("")
	require.NotEmpty(t, hdr)
	data := model1.NewTableData(client.GpuGVR)
	data.SetHeader("", hdr)
	assert.Greater(t, data.HeaderCount(), 0)
	assert.Equal(t, 0, data.RowCount())
}
