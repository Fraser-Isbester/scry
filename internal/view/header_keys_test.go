// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// headerViews are the views that name the keys of the header.
func headerViews() map[string]func() ResourceViewer {
	return map[string]func() ResourceViewer{
		"pods":         func() ResourceViewer { return NewPod(client.PodGVR) },
		"containers":   func() ResourceViewer { return NewContainer(client.CoGVR) },
		"deployments":  func() ResourceViewer { return NewDeploy(client.DpGVR) },
		"statefulsets": func() ResourceViewer { return NewStatefulSet(client.StsGVR) },
		"daemonsets":   func() ResourceViewer { return NewDaemonSet(client.DsGVR) },
		"services":     func() ResourceViewer { return NewService(client.SvcGVR) },
		"nodes":        func() ResourceViewer { return NewNode(client.NodeGVR) },
		"namespaces":   func() ResourceViewer { return NewNamespace(client.NsGVR) },
		"contexts":     func() ResourceViewer { return NewContext(client.CtGVR) },
		"fleets":       func() ResourceViewer { return NewFleets(client.FlGVR) },
	}
}

func initHeaderView(t *testing.T, e *fleetEnv, mk func() ResourceViewer) ResourceViewer {
	t.Helper()
	v := mk()
	require.NoError(t, v.Init(context.WithValue(context.Background(), internal.KeyApp, e.app)))
	// The keys that need a live cluster are bound when the view has data.
	browserOf(t, v).refreshActions()

	return v
}

// Every key a view names is a key it binds, or one that only a read-write
// context binds. Nothing is offered that does nothing.
func TestHeaderKeysAreBoundInTheirView(t *testing.T) {
	e := newFleetApp(t, true, "alpha", "beta")
	e.dial(t)
	for name, mk := range headerViews() {
		t.Run(name, func(t *testing.T) {
			v := initHeaderView(t, e, mk)
			k, ok := v.(headerKeyer)
			require.True(t, ok, "the view names its keys")
			names := k.HeaderKeys()
			require.NotEmpty(t, names)
			assert.LessOrEqual(t, len(names), ui.HeaderKeyCount+1)

			keys := ui.PickHeaderKeys(v.Hints(), names, false)
			t.Logf("%s: %v", name, keys)
			assert.NotEmpty(t, keys, "something to show")
			for _, n := range names {
				found := false
				for _, h := range v.Hints() {
					found = found || equalFold(h.Mnemonic, n)
				}
				assert.True(t, found, "%s names %q, which it does not bind", name, n)
			}
		})
	}
}

func equalFold(a, b string) bool {
	return len(a) == len(b) && (a == b || lower(a) == lower(b))
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}

	return string(b)
}

// A read-only context binds no key that writes, and the header offers none.
func TestHeaderKeysOfAReadOnlyContextHaveNoWrites(t *testing.T) {
	e := newFleetApp(t, true, "alpha", "beta")
	e.dial(t)
	e.app.Config.Bosun.ReadOnly = true
	for name, mk := range headerViews() {
		t.Run(name, func(t *testing.T) {
			v := initHeaderView(t, e, mk)
			for _, h := range v.Hints() {
				assert.False(t, h.Dangerous, "%s binds %q, which writes, in a read-only context", name, h.Mnemonic)
			}
			for _, k := range ui.PickHeaderKeys(v.Hints(), v.(headerKeyer).HeaderKeys(), true) {
				switch k.Label {
				case "edit", "delete", "kill", "restart", "drain", "cordon", "uncordon", "rename":
					t.Errorf("%s offers %q in a read-only context", name, k.Label)
				}
			}
		})
	}
}

func TestHeaderKeysOfTheTopViewAndTheFallback(t *testing.T) {
	e := newFleetApp(t, true, "alpha", "beta")
	e.dial(t)
	a := e.app

	// A view that names none shows its first hints, without digits and writes.
	hh := model.MenuHints{
		{Mnemonic: "1", Description: "default", Visible: true},
		{Mnemonic: "Ctrl-D", Description: "Delete", Visible: true, Dangerous: true},
		{Mnemonic: "x", Description: "Do", Visible: true},
	}
	keys := ui.FallbackHeaderKeys(hh)
	require.Len(t, keys, 1)
	assert.Equal(t, "<x>", keys[0].Key)
	_ = a
}
