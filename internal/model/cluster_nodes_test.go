// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model_test

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
)

func readiness(name, status string) runtime.Object {
	n := fakecluster.NewObject("v1", "Node", "", name)
	n.Object["status"] = map[string]any{"conditions": []any{
		map[string]any{"type": "MemoryPressure", "status": "False"},
		map[string]any{"type": "Ready", "status": status},
	}}

	return n
}

// allowAll lets every call be authorized.
type allowAll struct{ client.Connection }

func (allowAll) CanI(string, *client.GVR, string, []string) (bool, error) { return true, nil }

// allowedFactory is a nodedFactory whose connection may list.
type allowedFactory struct{ nodedFactory }

func (*allowedFactory) Client() client.Connection { return allowAll{client.NewTestAPIClient()} }

// fillingFactory tells its nodes are not all read yet.
type fillingFactory struct {
	allowedFactory
	synced bool
}

func (f *fillingFactory) HasSynced(*client.GVR, string) (bool, error) { return f.synced, nil }

func TestClusterNodesCountsReady(t *testing.T) {
	f := &allowedFactory{nodedFactory{nodes: []runtime.Object{
		readiness("a", "True"), readiness("b", "False"), readiness("c", "Unknown"), readiness("d", "True"),
		fakecluster.NewObject("v1", "Node", "", "no-conditions"),
	}}}

	n, err := model.NewCluster(f).Nodes(context.Background())

	require.NoError(t, err)
	assert.Equal(t, model.NodeCount{Ready: 2, Total: 5}, n)
}

func TestClusterNodesFillingCacheIsNotZero(t *testing.T) {
	f := &fillingFactory{allowedFactory: allowedFactory{nodedFactory{nodes: []runtime.Object{readiness("a", "True")}}}}

	n, err := model.NewCluster(f).Nodes(context.Background())
	require.ErrorIs(t, err, model.ErrNodesPending, "a partial list is not the count")
	assert.Equal(t, model.NodeCount{}, n)

	f.synced = true
	n, err = model.NewCluster(f).Nodes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, model.NodeCount{Ready: 1, Total: 1}, n)
}

func TestClusterNodesIsFresh(t *testing.T) {
	f := &allowedFactory{nodedFactory{nodes: []runtime.Object{readiness("a", "True")}}}
	c := model.NewCluster(f)
	n, _ := c.Nodes(context.Background())
	require.Equal(t, 1, n.Ready)

	f.nodedFactory.nodes = []runtime.Object{readiness("a", "False"), readiness("b", "True")}
	n, err := c.Nodes(context.Background())

	require.NoError(t, err)
	assert.Equal(t, model.NodeCount{Ready: 1, Total: 2}, n, "readiness is not a minute old")
}

// swappedFactory has its cache of nodes made anew under the first reads, as a
// change of namespace does: what those read is not whole.
type swappedFactory struct {
	fillingFactory
	asked, settleAt int
}

func (f *swappedFactory) ReadState(*client.GVR, string) (any, bool) {
	f.asked++

	return min(f.asked, f.settleAt), true
}

func TestClusterNodesReadUnderAReplacedCacheIsNotTheCount(t *testing.T) {
	f := &swappedFactory{
		fillingFactory: fillingFactory{
			allowedFactory: allowedFactory{nodedFactory{nodes: []runtime.Object{readiness("a", "True")}}}, synced: true,
		},
		settleAt: 100,
	}
	n, err := model.NewCluster(f).Nodes(context.Background())
	require.ErrorIs(t, err, model.ErrNodesPending)
	assert.Equal(t, model.NodeCount{}, n)

	// Once the cache is the same before and after, it was read whole.
	f.settleAt = f.asked
	n, err = model.NewCluster(f).Nodes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, model.NodeCount{Ready: 1, Total: 1}, n)
}
