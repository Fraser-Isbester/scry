// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dao

import (
	"slices"

	"github.com/fraser-isbester/bosun/internal/client"
)

// Scope describes how a resource is listed across a fleet of clusters.
type Scope int

const (
	// Merged lists the resource from every cluster in the fleet and merges rows.
	Merged Scope = iota
	// PerCluster lists the resource from one cluster at a time (the pinned
	// cluster or the current context) and shows that cluster in the title.
	PerCluster
	// PrimaryOnly is local to bosun or the primary context (e.g. contexts,
	// aliases, screen dumps) and is not merged across clusters.
	PrimaryOnly
)

// String returns a human-readable scope name.
func (s Scope) String() string {
	switch s {
	case Merged:
		return "merged"
	case PerCluster:
		return "per-cluster"
	case PrimaryOnly:
		return "primary-only"
	default:
		return "unknown"
	}
}

// mergedNonK8s are non-Kubernetes resources that a fleet lists from every
// cluster because their state is held by each cluster's own session.
var mergedNonK8s = []*client.GVR{client.PfGVR, client.HmGVR}

// perClusterGVRs are views that show one cluster at a time (the pinned cluster
// or the current context's cluster).
var perClusterGVRs = []*client.GVR{client.HmhGVR, client.WkGVR, client.PolGVR}

// FleetScope returns how gvr is scoped across a fleet of clusters.
// Kubernetes API resources (and unknown GVRs not registered as bosun-only
// non-resources) are Merged.
func FleetScope(gvr *client.GVR) Scope {
	if slices.Contains(perClusterGVRs, gvr) {
		return PerCluster
	}
	if slices.Contains(mergedNonK8s, gvr) {
		return Merged
	}
	res, err := MetaFor(nil).MetaFor(gvr)
	if err != nil {
		return Merged
	}
	if IsK8sMeta(res) {
		return Merged
	}

	return PrimaryOnly
}
