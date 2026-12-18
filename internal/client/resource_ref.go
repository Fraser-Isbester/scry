// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package client

import (
	"fmt"
	"path"
	"strings"
)

// ResourceRef is a typed, cluster-qualified identity for a Kubernetes resource
// or a fleet group row.
//
// It centralizes the wire encoding (ClusterSep / GroupSep) used at UI
// selection boundaries so callers inspect structured fields rather than
// parsing separator strings directly.
type ResourceRef struct {
	Cluster   string
	Namespace string
	Name      string
	Group     bool
}

// ParseResourceRef parses a raw row ID or resource path (plain, cluster-qualified,
// or group-qualified) into a typed ResourceRef.
func ParseResourceRef(raw string) ResourceRef {
	if strings.HasPrefix(raw, GroupSep) {
		ns, name := splitNSName(raw[len(GroupSep):])
		return ResourceRef{
			Namespace: ns,
			Name:      name,
			Group:     true,
		}
	}
	if i := strings.Index(raw, ClusterSep); i >= 0 {
		ns, name := splitNSName(raw[i+len(ClusterSep):])
		return ResourceRef{
			Cluster:   raw[:i],
			Namespace: ns,
			Name:      name,
		}
	}
	ns, name := splitNSName(raw)

	return ResourceRef{
		Namespace: ns,
		Name:      name,
	}
}

// NewResourceRef constructs a ResourceRef from a cluster name and a plain
// ns/name (or cluster-scoped name) path. A blank cluster yields an unqualified
// reference.
func NewResourceRef(cluster, p string) ResourceRef {
	ns, name := splitNSName(p)

	return ResourceRef{
		Cluster:   cluster,
		Namespace: ns,
		Name:      name,
	}
}

// NewGroupRef constructs a group ResourceRef standing for an object across
// multiple clusters.
func NewGroupRef(p string) ResourceRef {
	ns, name := splitNSName(p)

	return ResourceRef{
		Namespace: ns,
		Name:      name,
		Group:     true,
	}
}

// Path returns the plain ns/name (or name) resource path without any cluster or
// group qualifier.
func (r ResourceRef) Path() string {
	return FQN(r.Namespace, r.Name)
}

// String encodes the ResourceRef into the separator-delimited wire format used
// at UI selection boundaries.
func (r ResourceRef) String() string {
	p := r.Path()
	if r.Group {
		return GroupSep + p
	}
	if r.Cluster != "" {
		return r.Cluster + ClusterSep + p
	}

	return p
}

// Display renders the ResourceRef for humans without control characters:
// "ns/name@cluster" when cluster-qualified, or "ns/name" otherwise.
func (r ResourceRef) Display() string {
	p := r.Path()
	if r.Group || r.Cluster == "" {
		return p
	}

	return p + "@" + r.Cluster
}

// IsQualified reports whether the reference names a specific cluster.
func (r ResourceRef) IsQualified() bool {
	return r.Cluster != ""
}

// IsGroup reports whether the reference stands for a multi-cluster group row.
func (r ResourceRef) IsGroup() bool {
	return r.Group
}

// IsZero reports whether all fields of the reference are empty.
func (r ResourceRef) IsZero() bool {
	return !r.Group && r.Cluster == "" && r.Namespace == "" && r.Name == ""
}

// WithCluster returns a copy of r qualified for cluster, clearing any group flag.
func (r ResourceRef) WithCluster(cluster string) ResourceRef {
	r.Cluster = cluster
	r.Group = false

	return r
}

// LocalPath validates r against the cluster conn is bound to and returns the
// unqualified resource path. An unqualified reference, or one qualified for
// conn's active context, is accepted. A group reference or one targeting
// another cluster (or with a nil connection) is refused.
func (r ResourceRef) LocalPath(conn Connection) (string, error) {
	if r.Group {
		id := r.String()
		return id, &GroupRowError{ID: id}
	}
	p := r.Path()
	if r.Cluster == "" {
		return p, nil
	}
	if conn == nil {
		return p, fmt.Errorf("%w: %q is qualified for cluster %q but nothing is bound to a cluster", ErrWrongCluster, p, r.Cluster)
	}
	if bound := conn.ActiveContext(); bound != r.Cluster {
		return p, fmt.Errorf("%w: %q is qualified for cluster %q but this is cluster %q", ErrWrongCluster, p, r.Cluster, bound)
	}

	return p, nil
}

func splitNSName(p string) (ns, name string) {
	ns, name = path.Split(p)

	return strings.Trim(ns, "/"), name
}
