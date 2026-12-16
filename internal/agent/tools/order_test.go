// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// A change dropped for having no effect has one again after the change before it.
func TestNoChangeCountsAsAChangeToItsObject(t *testing.T) {
	to := func(n int) map[string]any { return on("east", map[string]any{"replicas": n}) }
	e := modeEnv(t, agent.ModeSkip, nil)
	rr := e.stageAll(e.reg, stepCall("1", "scale", to(5)), stepCall("2", "scale", to(2)))
	assert.False(t, rr[1].IsError, rr[1].Text)
	assert.Equal(t, int64(2), e.liveReplicas("east"), "the last one asked for holds")

	e = modeEnv(t, agent.ModeSkip, nil)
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
	e := modeEnv(t, agent.ModeSkip, nil)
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
	e = modeEnv(t, agent.ModeSkip, nil, func(o *tools.Options) {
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
