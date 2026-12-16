// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package render_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/model1"
	"github.com/fraser-isbester/bosun/internal/render"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/tools/clientcmd/api"
)

func TestContextHeader(t *testing.T) {
	var c render.Context

	assert.Len(t, c.Header(""), 7, "the last is the hidden one that orders by reach")
}

// The fleet columns are for the default view, not only for the wide one.
func TestContextHeaderFleetColumnsAreNotWide(t *testing.T) {
	var c render.Context

	for _, name := range []string{"FLEET", "HEALTH"} {
		idx, ok := c.Header("").IndexOf(name, false)
		require.True(t, ok, name)
		col := c.Header("")[idx]
		assert.False(t, col.Wide, name)
		assert.False(t, col.Hide, name)
	}
}

func TestContextRender(t *testing.T) {
	uu := map[string]struct {
		ctx *render.NamedContext
		e   model1.Row
	}{
		"active": {
			ctx: &render.NamedContext{
				Name: "c1",
				Context: &api.Context{
					LocationOfOrigin: "fred",
					Cluster:          "c1",
					AuthInfo:         "u1",
					Namespace:        "ns1",
				},
				Config: &config{},
			},
			e: model1.Row{
				ID:     "c1",
				Fields: model1.Fields{"c1", "c1", "u1", "ns1", "", "", "5"},
			},
		},
		"fleet_member": {
			ctx: &render.NamedContext{
				Name:    "c1",
				Context: &api.Context{Cluster: "c1", AuthInfo: "u1", Namespace: "ns1"},
				Config:  &config{},
				Fleet:   "member",
				Health:  "degraded",
			},
			e: model1.Row{
				ID:     "c1",
				Fields: model1.Fields{"c1", "c1", "u1", "ns1", "member", "degraded", "5"},
			},
		},
	}

	var r render.Context
	for k := range uu {
		uc := uu[k]
		t.Run(k, func(t *testing.T) {
			row := model1.NewRow(4)
			err := r.Render(uc.ctx, "", &row)

			require.NoError(t, err)
			assert.Equal(t, uc.e, row)
		})
	}
}

// ----------------------------------------------------------------------------
// Helpers...

type config struct{}

func (config) CurrentContextName() (string, error) {
	return "fred", nil
}

// Contexts can be ordered with the ones that can't be reached first, by a
// column that is not shown.
func TestContextReachOrdersTheWorstFirst(t *testing.T) {
	var c render.Context
	idx, ok := c.Header("").IndexOf(render.ReachCol, true)
	require.True(t, ok)
	assert.True(t, c.Header("")[idx].Hide)

	rank := func(health string) string {
		var r model1.Row
		require.NoError(t, c.Render(&render.NamedContext{
			Name: "c1", Context: &api.Context{}, Config: &config{}, Fleet: "member", Health: health,
		}, "", &r))

		return r.Fields[idx]
	}
	order := []string{"offline", "stale", "syncing", "connecting", "live", ""}
	for i := 1; i < len(order); i++ {
		assert.Less(t, rank(order[i-1]), rank(order[i]), "%q before %q", order[i-1], order[i])
	}
	assert.Equal(t, rank("offline"), rank("skipped"), "a cluster that was not dialed can't be reached either")
}
