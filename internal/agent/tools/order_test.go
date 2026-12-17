// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// A change dropped for having no effect has one again after the change before it.
func TestNoChangeCountsAsAChangeToItsObject(t *testing.T) {
	to := func(n int) map[string]any { return on("east", map[string]any{"replicas": n}) }
	e := modeEnv(t, agent.ModeDanger, nil)
	rr := e.stageAll(e.reg, stepCall("1", "scale", to(5)), stepCall("2", "scale", to(2)))
	assert.False(t, rr[1].IsError, rr[1].Text)
	assert.Equal(t, int64(2), e.liveReplicas("east"), "the last one asked for holds")

	e = modeEnv(t, agent.ModeDanger, nil)
	res := e.call("apply_changes", changes(step("scale", to(5)), step("scale", to(2))))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "both about")
	assert.Equal(t, int64(2), e.liveReplicas("east"))
}

// What waits for an earlier change holds back the later ones to its objects.
func TestChangesToOneObjectKeepTheirOrder(t *testing.T) {
	cm := func(name, v string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\n  namespace: default\ndata:\n  k: " + v + "\n"
	}
	call := func(id string, docs ...string) agent.ToolCall {
		return stepCall(id, "apply_manifest", map[string]any{"cluster": "east", "manifest": strings.Join(docs, "---\n")})
	}
	e := modeEnv(t, agent.ModeDanger, nil)
	for _, r := range e.stageAll(e.reg, call("1", cm("a", "one")), call("2", cm("a", "two"), cm("b", "two")), call("3", cm("b", "three"))) {
		require.False(t, r.IsError, r.Text)
	}
	b, _ := e.cl["east"].Get(cmGVR, "default", "b")
	got, _, _ := unstructured.NestedString(b.Object, "data", "k")
	assert.Equal(t, "three", got)
}

func TestEachChangeIsRecordedAsSoonAsItIsMade(t *testing.T) {
	var e *env
	var during []tools.Record
	e = modeEnv(t, agent.ModeDanger, nil, func(o *tools.Options) {
		o.AllowExec, o.Exec = true, execFn(func() { during = e.audit.records() })
	})
	res := e.call("apply_changes", changes(
		step("scale", on("east", map[string]any{"replicas": 4})),
		step("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"ls"}}),
		step("scale", on("west", map[string]any{"replicas": 4})),
	))
	require.False(t, res.IsError, res.Text)
	require.Len(t, during, 1, "the first change is on record while the second runs")
	assert.Equal(t, "scale", during[0].Tool)
	assert.Equal(t, tools.OutcomeOK, during[0].Outcome)
	var order []string
	for _, r := range e.audit.records() {
		order = append(order, r.Tool)
	}
	assert.Equal(t, []string{"scale", "exec", "scale", "apply_changes"}, order, "each once")
}

// A call that is held back holds back what comes after it on its clusters.
func TestNothingOvertakesAHeldCall(t *testing.T) {
	to := func(cluster string, n int) map[string]any { return on(cluster, map[string]any{"replicas": n}) }
	doomed := map[string]any{"cluster": "east", "resource": "configmaps", "name": "doomed", "namespace": "default"}
	run := func(t *testing.T, answer func(e *env, a *agent.Approval) agent.Decision) (*env, []agent.ToolResult) {
		e := modeEnv(t, agent.ModeSafety, nil)
		e.cl["east"].Add(fakecluster.NewObject("v1", "ConfigMap", "default", "doomed"))
		e.answer = func(a *agent.Approval) agent.Decision { return answer(e, a) }

		rr := e.stageAll(e.reg,
			stepCall("1", "scale", to("east", 3)), stepCall("2", "scale", to("east", 4)),
			stepCall("3", "delete_resource", doomed), stepCall("4", "scale", to("west", 5)),
		)

		return e, rr
	}
	left := func(e *env) bool {
		_, ok := e.cl["east"].Get(cmGVR, "default", "doomed")
		return ok
	}

	e, rr := run(t, func(*env, *agent.Approval) agent.Decision { return agent.ApproveOnce })
	for _, r := range rr {
		assert.False(t, r.IsError, r.Text)
	}
	var order []string
	for _, r := range e.audit.records() {
		order = append(order, r.Cluster+" "+r.Object)
	}
	require.Len(t, order, 4)
	assert.Contains(t, order[0], "east deploy")
	assert.Contains(t, order[1], "west deploy", "other clusters go on")
	assert.Contains(t, order[2], "east deploy")
	assert.Contains(t, order[3], "doomed")
	assert.False(t, left(e))
	assert.Len(t, e.asked, 2)

	e, rr = run(t, func(e *env, _ *agent.Approval) agent.Decision {
		if len(e.asked) == 2 {
			return agent.Deny
		}
		return agent.ApproveOnce
	})
	assert.True(t, rr[2].IsError)
	assert.True(t, left(e), "denied with the change before it")

	e, rr = run(t, func(e *env, _ *agent.Approval) agent.Decision {
		if len(e.asked) == 2 {
			e.edit(func(o *unstructured.Unstructured) {
				_ = unstructured.SetNestedField(o.Object, int64(9), "spec", "replicas")
			})
		}
		return agent.ApproveOnce
	})
	assert.True(t, rr[1].IsError)
	assert.Contains(t, rr[2].Text, "not run")
	assert.True(t, left(e), "stopped by the failure before it")
}
