// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package model

import (
	"context"
	"errors"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/dao"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/cache"
	mv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

const (
	clusterCacheSize   = 100
	clusterCacheExpiry = 1 * time.Minute
	clusterNodesKey    = "nodes"
)

type (
	// MetricsServer gather metrics information from pods and nodes.
	MetricsServer interface {
		MetricsService

		ClusterLoad(*v1.NodeList, *mv1beta1.NodeMetricsList, *client.ClusterMetrics) error
		NodesMetrics(*v1.NodeList, *mv1beta1.NodeMetricsList, client.NodesMetrics)
		PodsMetrics(*mv1beta1.PodMetricsList, client.PodsMetrics)
	}

	// MetricsService calls the metrics server for metrics info.
	MetricsService interface {
		HasMetrics() bool
		FetchNodesMetrics(ctx context.Context) (*mv1beta1.NodeMetricsList, error)
		FetchPodsMetrics(ctx context.Context, ns string) (*mv1beta1.PodMetricsList, error)
	}

	// Cluster represents a kubernetes resource.
	Cluster struct {
		factory dao.Factory
		cache   *cache.LRUExpireCache
	}
)

// NewCluster returns a new cluster info resource.
func NewCluster(f dao.Factory) *Cluster {
	return &Cluster{
		factory: f,
		cache:   cache.NewLRUExpireCache(clusterCacheSize),
	}
}

// Version returns the current K8s cluster version.
func (c *Cluster) Version() string {
	info, err := c.factory.Client().ServerVersion()
	if err != nil || info == nil {
		return client.NA
	}

	return info.GitVersion
}

// ContextName returns the context name.
func (c *Cluster) ContextName() string {
	n, err := c.factory.Client().Config().CurrentContextName()
	if err != nil {
		return client.NA
	}
	return n
}

// ClusterName returns the context name.
func (c *Cluster) ClusterName() string {
	n, err := c.factory.Client().Config().CurrentClusterName()
	if err != nil {
		return client.NA
	}
	return n
}

// UserName returns the user name.
func (c *Cluster) UserName() string {
	n, err := c.factory.Client().Config().CurrentUserName()
	if err != nil {
		return client.NA
	}
	return n
}

// ErrNodesPending says the nodes of the cluster are yet to be read whole. It is
// not a cluster of no nodes.
var ErrNodesPending = errors.New("nodes not read yet")

// nodeReads is how often the nodes are read before they are left for later:
// the first read of all is what makes their cache known.
const nodeReads = 2

// Nodes counts the nodes of the cluster, and those that are ready. It reads
// the cache of the informer, as Metrics does, and starts that informer on a
// cluster that has no source of usage and so had none. It does not wait for the
// cache to fill. What it reads is kept for Metrics, so that asking for both
// lists the nodes once.
func (c *Cluster) Nodes(ctx context.Context) (NodeCount, error) {
	if c.nodesPending() {
		return NodeCount{}, ErrNodesPending
	}
	for range nodeReads {
		// As in listWhole: only a cache that was synced before the read, and is
		// the same one after, was read whole. A change of namespace makes it anew.
		before, whole := readState(c.factory, client.NodeGVR, client.BlankNamespace)
		nn, err := dao.FetchNodes(ctx, c.factory, "")
		if err != nil {
			return NodeCount{}, err
		}
		if nn == nil {
			return NodeCount{}, errors.New("unable to fetch nodes list")
		}
		after, _ := readState(c.factory, client.NodeGVR, client.BlankNamespace)
		if after != before || (after != nil && !whole) {
			continue
		}
		if len(nn.Items) > 0 {
			c.cache.Add(clusterNodesKey, nn, clusterCacheExpiry)
		}

		return countNodes(nn), nil
	}

	return NodeCount{}, ErrNodesPending
}

func countNodes(nn *v1.NodeList) NodeCount {
	n := NodeCount{Total: len(nn.Items)}
	for i := range nn.Items {
		for _, cond := range nn.Items[i].Status.Conditions {
			if cond.Type == v1.NodeReady {
				if cond.Status == v1.ConditionTrue {
					n.Ready++
				}
				break
			}
		}
	}

	return n
}

// Metrics gathers node level metrics and compute utilization percentages.
func (c *Cluster) Metrics(ctx context.Context, mx *client.ClusterMetrics) error {
	var (
		nn  *v1.NodeList
		err error
	)
	if v, ok := c.cache.Get(clusterNodesKey); ok {
		if nl, ok := v.(*v1.NodeList); ok {
			nn = nl
		}
	} else {
		if nn, err = dao.FetchNodes(ctx, c.factory, ""); err != nil {
			return err
		}
	}
	if nn == nil {
		return errors.New("unable to fetch nodes list")
	}
	if len(nn.Items) > 0 {
		c.cache.Add(clusterNodesKey, nn, clusterCacheExpiry)
	} else if c.nodesPending() {
		// No nodes from a cache that is still filling is not a cluster of no
		// nodes: its load is on its way, and must not be summed as zero.
		return client.ErrMetricsPending
	}
	var nmx *mv1beta1.NodeMetricsList
	// The source is the connection's own, which may change with its configuration.
	mxs := client.DialMetrics(c.factory.Client())
	if nmx, err = mxs.FetchNodesMetrics(ctx); err != nil {
		return err
	}

	return mxs.ClusterLoad(nn, nmx, mx)
}

// nodesPending tells if the nodes of the cluster are yet to be read whole.
func (c *Cluster) nodesPending() bool {
	f, ok := c.factory.(interface {
		HasSynced(gvr *client.GVR, ns string) (bool, error)
	})
	if !ok {
		return false
	}
	synced, err := f.HasSynced(client.NodeGVR, client.ClusterScope)

	return err == nil && !synced
}
