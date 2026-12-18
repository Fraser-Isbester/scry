// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package client_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubConn struct {
	client.Connection
	ctx string
}

func (s stubConn) ActiveContext() string { return s.ctx }

func TestParseResourceRef(t *testing.T) {
	const eks = "arn:aws:eks:us-east-1:123:cluster/prod"

	tests := map[string]struct {
		raw  string
		want client.ResourceRef
		path string
		disp string
	}{
		"empty": {
			raw:  "",
			want: client.ResourceRef{},
			path: "",
			disp: "",
		},
		"plain namespaced": {
			raw:  "default/web",
			want: client.ResourceRef{Namespace: "default", Name: "web"},
			path: "default/web",
			disp: "default/web",
		},
		"plain cluster-scoped": {
			raw:  "node-1",
			want: client.ResourceRef{Name: "node-1"},
			path: "node-1",
			disp: "node-1",
		},
		"plain dash scope": {
			raw:  "-/node-1",
			want: client.ResourceRef{Namespace: "-", Name: "node-1"},
			path: "-/node-1",
			disp: "-/node-1",
		},
		"cluster qualified": {
			raw:  client.ClusterFQN("east", "default/web"),
			want: client.ResourceRef{Cluster: "east", Namespace: "default", Name: "web"},
			path: "default/web",
			disp: "default/web@east",
		},
		"eks arn cluster": {
			raw:  client.ClusterFQN(eks, "ns1/p1"),
			want: client.ResourceRef{Cluster: eks, Namespace: "ns1", Name: "p1"},
			path: "ns1/p1",
			disp: "ns1/p1@" + eks,
		},
		"cluster qualified empty path": {
			raw:  client.ClusterFQN("east", ""),
			want: client.ResourceRef{Cluster: "east"},
			path: "",
			disp: "@east",
		},
		"group qualified": {
			raw:  client.GroupFQN("default/api"),
			want: client.ResourceRef{Namespace: "default", Name: "api", Group: true},
			path: "default/api",
			disp: "default/api",
		},
		"gpu compound id": {
			raw:  "use1" + client.ClusterSep + "n1|3|ml/train-1",
			want: client.ResourceRef{Cluster: "use1", Namespace: "n1|3|ml", Name: "train-1"},
			path: "n1|3|ml/train-1",
			disp: "n1|3|ml/train-1@use1",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := client.ParseResourceRef(tc.raw)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.path, got.Path())
			assert.Equal(t, tc.disp, got.Display())
			assert.Equal(t, tc.raw, got.String())
			assert.NotContains(t, got.Display(), client.ClusterSep)
			assert.NotContains(t, got.Display(), client.GroupSep)
		})
	}
}

func TestResourceRefPredicatesAndBuilders(t *testing.T) {
	var zero client.ResourceRef
	assert.True(t, zero.IsZero())
	assert.False(t, zero.IsQualified())
	assert.False(t, zero.IsGroup())

	r := client.NewResourceRef("west", "kube-system/coredns")
	assert.False(t, r.IsZero())
	assert.True(t, r.IsQualified())
	assert.False(t, r.IsGroup())
	assert.Equal(t, "west", r.Cluster)
	assert.Equal(t, "kube-system", r.Namespace)
	assert.Equal(t, "coredns", r.Name)
	assert.Equal(t, client.ClusterFQN("west", "kube-system/coredns"), r.String())

	g := client.NewGroupRef("default/web")
	assert.False(t, g.IsZero())
	assert.False(t, g.IsQualified())
	assert.True(t, g.IsGroup())
	assert.Equal(t, client.GroupFQN("default/web"), g.String())

	rebound := g.WithCluster("east")
	assert.False(t, rebound.IsGroup())
	assert.True(t, rebound.IsQualified())
	assert.Equal(t, "east", rebound.Cluster)
	assert.Equal(t, "default/web", rebound.Path())
}

func TestResourceRefLocalPath(t *testing.T) {
	east := stubConn{ctx: "east"}

	t.Run("unqualified", func(t *testing.T) {
		got, err := client.ParseResourceRef("default/web").LocalPath(east)
		require.NoError(t, err)
		assert.Equal(t, "default/web", got)
	})

	t.Run("matching cluster", func(t *testing.T) {
		got, err := client.NewResourceRef("east", "default/web").LocalPath(east)
		require.NoError(t, err)
		assert.Equal(t, "default/web", got)
	})

	t.Run("wrong cluster", func(t *testing.T) {
		_, err := client.NewResourceRef("west", "default/web").LocalPath(east)
		require.ErrorIs(t, err, client.ErrWrongCluster)
		assert.Contains(t, err.Error(), `"west"`)
		assert.Contains(t, err.Error(), `"east"`)
	})

	t.Run("nil connection", func(t *testing.T) {
		_, err := client.NewResourceRef("west", "default/web").LocalPath(nil)
		require.ErrorIs(t, err, client.ErrWrongCluster)
	})

	t.Run("group ref refused", func(t *testing.T) {
		_, err := client.NewGroupRef("default/web").LocalPath(east)
		require.ErrorIs(t, err, client.ErrGroupRow)
	})
}

func TestParseResourceRefZeroAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(100, func() {
		ref := client.ParseResourceRef("default/web")
		_ = ref.IsGroup()
		_ = ref.IsQualified()
	})
	assert.Zero(t, allocs)
}
