// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// The fleet is the scope of a read that names no cluster. Every cluster is
// accounted for: one that could not be read is named, never taken for one
// without the object.
func TestAReadWithoutAClusterReadsTheFleet(t *testing.T) {
	e := setup(t, nil, []string{"east", "west", "dead"}, "dead")
	for name, a := range map[string]map[string]any{
		"missing": {"resource": "pods", "namespace": "default"},
		"blank":   {"resource": "pods", "namespace": "default", "cluster": ""},
	} {
		res := e.call("list_resources", a)
		require.False(t, res.IsError, name+": "+res.Text)
		assert.Contains(t, res.Text, "- east: ok", name)
		assert.Contains(t, res.Text, "- west: ok", name)
		assert.Contains(t, res.Text, `- dead: unknown: cluster "dead" is unhealthy`, name)
		assert.Contains(t, res.Text, "== east ==\nNAME", name)
		assert.Contains(t, res.Text, "web-east", name)
		assert.Contains(t, res.Text, "web-west", name)
		last := e.audit.last()
		assert.Equal(t, "dead, east, west", last.Cluster, "the audit names the clusters, not \"all\"")
		assert.Equal(t, tools.OutcomeOK, last.Outcome)
	}
}

func TestAFleetReadTellsAbsentFromEmpty(t *testing.T) {
	e := setup(t, nil, []string{"east", "west"})
	e.cl["east"].Add(deployment("shop", "cart", 1, "cart:1"))

	res := e.call("get_resource", map[string]any{"resource": "deployments", "namespace": "shop", "name": "cart"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "- east: ok")
	assert.Contains(t, res.Text, "- west: not found")
	assert.Contains(t, res.Text, "== east ==")
	assert.NotContains(t, res.Text, "== west ==")

	res = e.call("list_resources", map[string]any{"resource": "deployments", "namespace": "shop"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "- west: none", "it answered, with nothing")
}

func TestAFleetReadCanBeNarrowed(t *testing.T) {
	e := setup(t, nil, []string{"east", "west", "north"})
	before := e.requests("north")
	res := e.call("list_resources", map[string]any{"resource": "pods", "namespace": "default", "clusters": []string{"west", "east"}})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "on 2 clusters")
	assert.NotContains(t, res.Text, "north")
	assert.Equal(t, before, e.requests("north"), "a cluster left out is not asked")

	res = e.call("list_resources", map[string]any{"resource": "pods", "namespace": "default", "clusters": []string{"mars"}})
	assert.True(t, res.IsError, "a named cluster must exist")
	assert.Contains(t, res.Text, `"mars"`)
}

func TestALongAnswerDoesNotHideTheClustersAfterIt(t *testing.T) {
	e := setup(t, func(o *tools.Options) { o.MaxResultBytes = 4096 }, []string{"east", "west"})
	for i := range 400 {
		e.cl["east"].Add(deployment("default", fmt.Sprintf("filler-%03d-%s", i, strings.Repeat("x", 20)), 1, "f:1"))
	}
	res := e.call("list_resources", map[string]any{"resource": "deployments", "namespace": "default", "limit": 500})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "- west: ok", "the status of every cluster comes first")
	assert.Contains(t, res.Text, "== west ==", "east's long answer is cut to its share")
}

func TestWritesStillNameTheirCluster(t *testing.T) {
	e := setup(t, nil, []string{"east", "west"})
	res := e.call("scale", map[string]any{"resource": "deployments", "namespace": "default", "name": "api", "replicas": 3})
	assert.True(t, res.IsError, "a change is made to a cluster it names, one change a cluster: apply_changes for several")
	assert.Empty(t, e.asked)
}

func TestDriftComparesTheFleetByDefault(t *testing.T) {
	e := setup(t, nil, []string{"east", "west", "dead"}, "dead")
	res := e.call("fleet_drift", map[string]any{"namespace": "default"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "east, west")
	assert.Contains(t, res.Text, `left out: cluster "dead" is unhealthy`, "a cluster of the fleet that cannot be read is named")

	res = e.call("fleet_drift", map[string]any{"namespace": "default", "clusters": []string{"east", "dead"}})
	assert.True(t, res.IsError, "a cluster that was named must be there")
}

// A long answer is cut to its share, and the cut is said, with the cluster.
func TestAFleetReadSaysWhatItCut(t *testing.T) {
	e := setup(t, func(o *tools.Options) { o.MaxResultBytes = 4096 }, []string{"east", "west"})
	for _, c := range []string{"east", "west"} {
		cm := fakecluster.NewObject("v1", "ConfigMap", "default", "big")
		_ = unstructured.SetNestedStringMap(cm.Object, map[string]string{"a": strings.Repeat("f\n", 2000)}, "data")
		e.cl[c].Add(cm)
	}
	res := e.call("describe_resource", map[string]any{"resource": "configmaps", "namespace": "default", "name": "big"})
	require.False(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "- east: ok (answer cut")
	assert.Contains(t, res.Text, "- west: ok (answer cut")
	assert.Contains(t, res.Text, "== west ==", "east's answer leaves room for west's")
	assert.True(t, res.Truncated)
}

func TestAFleetOfOneIsReadAsThatCluster(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	res := e.call("list_resources", map[string]any{"resource": "pods", "namespace": "default"})
	require.False(t, res.IsError, res.Text)
	assert.NotContains(t, res.Text, "on 1 clusters")
	assert.Contains(t, res.Text, "web-east")

	res = e.call("get_resource", map[string]any{"resource": "pods", "namespace": "default", "name": "nope"})
	assert.True(t, res.IsError, "a failure is a failure, as when the cluster is named")
	assert.Equal(t, "east", e.audit.last().Cluster)
}
