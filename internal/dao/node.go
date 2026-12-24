// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dao

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/fraser-isbester/scry/internal"
	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/render"
	"github.com/fraser-isbester/scry/internal/slogs"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	mv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

var (
	_ Accessor       = (*Node)(nil)
	_ NodeMaintainer = (*Node)(nil)
)

// Node represents a node model.
type Node struct {
	Resource
}

// Get returns a node resource.
func (n *Node) Get(ctx context.Context, path string) (runtime.Object, error) {
	path, err := n.local(path)
	if err != nil {
		return nil, err
	}
	// Wait for the informer: a node asked for right away, as on a cluster that
	// was not looked at yet, is there, only not cached yet.
	oo, err := n.getFactory().List(n.gvr, client.BlankNamespace, true, labels.Everything())
	if err != nil {
		return nil, err
	}

	var raw *unstructured.Unstructured
	for _, o := range oo {
		if u, ok := o.(*unstructured.Unstructured); ok && u.GetName() == path {
			raw = u
		}
	}
	if raw == nil {
		return nil, fmt.Errorf("unable to locate node %s", path)
	}

	var (
		nmx     *mv1beta1.NodeMetrics
		missing bool
	)
	if withMx, ok := ctx.Value(internal.KeyWithMetrics).(bool); ok && withMx {
		mxs := client.DialMetrics(n.Client())
		nmx, _ = mxs.FetchNodeMetrics(ctx, path)
		missing = nmx == nil && mxs.Spec() != nil
	}

	podCount := -1
	if shouldCountPods, _ := ctx.Value(internal.KeyPodCounting).(bool); shouldCountPods {
		if counts, err := n.podCounts(); err == nil {
			podCount = counts[path]
		}
	}

	nwm := &render.NodeWithMetrics{Raw: raw, MX: nmx, MXMissing: missing, PodCount: podCount}
	if g := loadGPU(ctx, n.getFactory(), true); g != nil {
		nwm.GPUCols, nwm.GPU = true, g.forNode(path)
	}

	return nwm, nil
}

// List returns a collection of node resources.
func (n *Node) List(ctx context.Context, ns string) ([]runtime.Object, error) {
	oo, err := n.Resource.List(ctx, ns)
	if err != nil {
		return oo, err
	}

	var (
		nmx client.NodesMetricsMap
		// A source other than metrics-server may know nothing of a node: say so.
		custom bool
	)
	if withMx, ok := ctx.Value(internal.KeyWithMetrics).(bool); withMx || !ok {
		mxs := client.DialMetrics(n.Client())
		nmx, _ = mxs.FetchNodesMetricsMap(ctx)
		custom = mxs.Spec() != nil
	}

	gpus := loadGPU(ctx, n.getFactory(), true)
	shouldCountPods, _ := ctx.Value(internal.KeyPodCounting).(bool)
	var podCounts map[string]int
	if shouldCountPods {
		podCounts, err = n.podCounts()
		if err != nil {
			slog.Error("Unable to get pods count", slogs.Error, err)
		}
	}
	res := make([]runtime.Object, 0, len(oo))
	for _, o := range oo {
		u, ok := o.(*unstructured.Unstructured)
		if !ok {
			return res, fmt.Errorf("expecting *unstructured.Unstructured but got `%T", o)
		}

		fqn := extractFQN(o)
		_, name := client.Namespaced(fqn)
		podCount := -1
		if shouldCountPods {
			podCount = podCounts[name]
		}
		nwm := &render.NodeWithMetrics{
			Raw:       u,
			MX:        nmx[name],
			MXMissing: custom && nmx[name] == nil,
			PodCount:  podCount,
		}
		if gpus != nil {
			nwm.GPUCols, nwm.GPU = true, gpus.forNode(name)
		}
		res = append(res, nwm)
	}

	return res, nil
}

// podCounts returns the number of pods scheduled on each node.
func (n *Node) podCounts() (map[string]int, error) {
	oo, err := n.getFactory().List(client.PodGVR, client.BlankNamespace, false, labels.Everything())
	if err != nil {
		return nil, err
	}

	counts := make(map[string]int)
	for _, o := range oo {
		u, ok := o.(*unstructured.Unstructured)
		if !ok {
			return counts, fmt.Errorf("expecting *Unstructured but got `%T", o)
		}
		spec, ok := u.Object["spec"].(map[string]any)
		if !ok {
			return counts, fmt.Errorf("expecting spec interface map but got `%T", o)
		}
		if node, ok := spec["nodeName"].(string); ok {
			counts[node]++
		}
	}

	return counts, nil
}

// ensureCordoned returns whether the given node has been cordoned
func (n *Node) ensureCordoned(path string) (bool, error) {
	o, err := FetchNode(context.Background(), n.Factory, path)
	if err != nil {
		return false, err
	}

	return o.Spec.Unschedulable, nil
}

// ----------------------------------------------------------------------------
// Helpers...

// FetchNode retrieves a node.
func FetchNode(_ context.Context, f Factory, path string) (*v1.Node, error) {
	path, err := LocalPath(f, path)
	if err != nil {
		return nil, err
	}
	_, n := client.Namespaced(path)
	auth, err := f.Client().CanI(client.ClusterScope, client.NodeGVR, n, client.GetAccess)
	if err != nil {
		return nil, err
	}
	if !auth {
		return nil, fmt.Errorf("user is not authorized to list nodes")
	}

	o, err := f.Get(client.NodeGVR, client.FQN(client.ClusterScope, path), true, labels.Everything())
	if err != nil {
		return nil, err
	}

	var node v1.Node
	err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.(*unstructured.Unstructured).Object, &node)
	if err != nil {
		return nil, err
	}

	return &node, nil
}

// FetchNodes retrieves all nodes.
func FetchNodes(_ context.Context, f Factory, _ string) (*v1.NodeList, error) {
	auth, err := f.Client().CanI(client.ClusterScope, client.NodeGVR, "", client.ListAccess)
	if err != nil {
		return nil, err
	}
	if !auth {
		return nil, fmt.Errorf("user is not authorized to list nodes")
	}

	oo, err := f.List(client.NodeGVR, "", false, labels.Everything())
	if err != nil {
		return nil, err
	}
	nn := make([]v1.Node, 0, len(oo))
	for _, o := range oo {
		var node v1.Node
		err = runtime.DefaultUnstructuredConverter.FromUnstructured(o.(*unstructured.Unstructured).Object, &node)
		if err != nil {
			return nil, err
		}
		nn = append(nn, node)
	}

	return &v1.NodeList{Items: nn}, nil
}
