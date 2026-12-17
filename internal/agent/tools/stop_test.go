// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestACommandThatFailsStopsItsCluster(t *testing.T) {
	env := func() *env {
		return modeEnv(t, agent.ModeSafety, nil, func(o *tools.Options) {
			o.AllowExec, o.Exec = true, &fakeExec{code: 1, out: "migrating\nno such table"}
		})
	}
	migrate := map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"migrate"}}

	e := env()
	rr := e.stageAll(e.reg, stepCall("1", "exec", migrate), stepCall("2", "delete_resource", on("east", nil)), stepCall("3", "delete_resource", on("west", nil)))
	for _, want := range []string{"exit code: 1", "no such table", "warning on stderr"} {
		assert.Contains(t, rr[0].Text, want)
	}
	assert.Contains(t, rr[1].Text, "not run")
	assert.True(t, e.intact("east"))
	assert.False(t, e.intact("west"), "other clusters go on")

	e = env()
	res := e.call("apply_changes", changes(step("exec", migrate), step("delete_resource", on("east", nil)), step("delete_resource", on("west", nil))))
	assert.True(t, res.IsError)
	for _, want := range []string{"1 of 3 changes made", "1. east: FAILED: exit code: 1", "no such table", "warning on stderr", "2. east: NOT RUN", "3. west: done"} {
		assert.Contains(t, res.Text, want)
	}
	assert.True(t, e.intact("east"))
}

// What is known not to run is not asked about.
func TestNothingIsAskedAboutAClusterThatFailed(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.cl["east"].Add(fakecluster.NewObject("v1", "ConfigMap", "default", "cfg"))
	e.answer = func(*agent.Approval) agent.Decision {
		if len(e.asked) == 1 {
			e.edit(func(o *unstructured.Unstructured) {
				_ = unstructured.SetNestedField(o.Object, int64(9), "spec", "replicas")
			})
		}

		return agent.ApproveOnce
	}
	to := func(cluster string, n int) map[string]any { return on(cluster, map[string]any{"replicas": n}) }
	rr := e.stageAll(e.reg,
		stepCall("1", "scale", to("east", 3)),
		stepCall("2", "apply_changes", changes(step("scale", to("west", 5)), step("scale", to("east", 4)))),
		stepCall("3", "scale", to("east", 6)),
	)
	assert.True(t, rr[0].IsError)
	require.Len(t, e.asked, 2)
	assert.Contains(t, e.asked[1].Summary, "replicas 2 → 5")
	assert.NotContains(t, e.asked[1].Detail, "east")
	assert.Contains(t, rr[1].Text, "1. west: done")
	assert.Contains(t, rr[1].Text, "2. east: NOT RUN")
	assert.Contains(t, rr[2].Text, "not run")
	assert.Equal(t, int64(9), e.liveReplicas("east"))
	for _, r := range e.audit.records() {
		if r.Tool == "apply_changes" {
			assert.Equal(t, tools.DecisionApproved, r.Decision, "the user did decide on what ran")
		}
	}
}
