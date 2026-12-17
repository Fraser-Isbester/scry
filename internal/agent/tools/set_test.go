// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func step(tool string, args map[string]any) map[string]any {
	return map[string]any{"tool": tool, "args": args}
}

func on(cluster string, a map[string]any) map[string]any {
	out := map[string]any{"cluster": cluster, "resource": "deploy", "name": "api", "namespace": "default"}
	for k, v := range a {
		out[k] = v
	}

	return out
}

func changes(cc ...map[string]any) map[string]any { return map[string]any{"changes": cc} }

func TestASetIsAskedAboutOnce(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	res := e.call("apply_changes", changes(
		step("delete_resource", on("east", nil)),
		step("scale", on("west", map[string]any{"replicas": 5})),
		step("apply_manifest", map[string]any{"cluster": "east", "manifest": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: made\n  namespace: default\n"}),
	))
	require.False(t, res.IsError, res.Text)
	require.Len(t, e.asked, 1)
	a := e.asked[0]
	assert.Equal(t, "apply_changes", a.Tool)
	assert.ElementsMatch(t, []string{"east", "west"}, a.Action.Clusters)
	assert.Empty(t, a.Action.Cluster)
	assert.False(t, a.CanTrust)
	assert.Contains(t, a.Summary, "3 changes on 2 clusters")
	for _, want := range []string{
		"east (prod-e): 2 changes", "west (prod-w): 1 change",
		"1. delete deployment default/api", "2. deployment default/api: replicas 2 → 5", "3. apply 1 object: configmap default/made",
		"new object",
	} {
		assert.Contains(t, a.Detail, want)
	}
	assert.Less(t, strings.Index(a.Detail, "3. apply"), strings.Index(a.Detail, "2. deployment"), "grouped by cluster")

	_, ok := e.cl["east"].Get(deployGVR, "default", "api")
	assert.False(t, ok)
	_, ok = e.cl["east"].Get(cmGVR, "default", "made")
	assert.True(t, ok)
	assert.Equal(t, int64(5), e.liveReplicas("west"))
	assert.Contains(t, res.Text, "3 of 3 changes made")
	assert.Contains(t, res.Text, "1. east: done: deleted deployment default/api")

	rr := e.audit.records()
	require.Len(t, rr, 4, "one per change and one for the call")
	assert.Equal(t, []string{"delete_resource", "scale", "apply_manifest", "apply_changes"}, []string{rr[0].Tool, rr[1].Tool, rr[2].Tool, rr[3].Tool})
	for _, rec := range rr {
		assert.Equal(t, tools.DecisionApproved, rec.Decision, rec.Tool)
		assert.Equal(t, tools.ByUser, rec.DecidedBy, rec.Tool)
		assert.Equal(t, tools.OutcomeOK, rec.Outcome, rec.Tool)
	}
}

func TestADeniedSetChangesNothing(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.answer = func(*agent.Approval) agent.Decision {
		assert.True(t, e.intact("east"))
		assert.True(t, e.intact("west"))
		return agent.Deny
	}
	res := e.call("apply_changes", changes(step("delete_resource", on("east", nil)), step("delete_resource", on("west", nil))))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "denied")
	assert.Len(t, e.asked, 1)
	assert.True(t, e.intact("east"))
	assert.True(t, e.intact("west"))
	for _, rec := range e.audit.records() {
		assert.Equal(t, tools.DecisionDenied, rec.Decision)
	}
}

func TestASetThatCannotBePlannedIsRefusedWhole(t *testing.T) {
	ro := func(o *tools.Options) { o.ReadOnly = func(c string) bool { return c == "west" } }
	good := step("delete_resource", on("east", nil))
	uu := map[string]struct {
		bad  map[string]any
		want string
	}{
		"read-only":      {step("scale", on("west", map[string]any{"replicas": 3})), "read-only"},
		"missing-object": {step("delete_resource", on("east", map[string]any{"name": "ghost"})), "ghost"},
		"same-object":    {step("scale", on("east", map[string]any{"replicas": 3})), "both about"},
		"bad-arguments":  {step("scale", map[string]any{"cluster": "east"}), "invalid arguments"},
		"no-cluster":     {step("delete_resource", map[string]any{"resource": "deploy", "name": "api", "namespace": "default"}), "cluster"},
		"unknown-tool":   {step("get_resource", on("east", nil)), "tool"},
		"nested":         {step("apply_changes", changes(good)), "tool"},
		"exec-is-off":    {step("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"ls"}}), "tool"},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			e := modeEnv(t, agent.ModeDanger, nil, ro)
			res := e.call("apply_changes", changes(good, u.bad))
			assert.True(t, res.IsError)
			assert.Contains(t, res.Text, u.want)
			assert.Empty(t, e.asked)
			assert.True(t, e.intact("east"), "not even the good one")
			assert.True(t, e.intact("west"))
		})
	}
	e := modeEnv(t, agent.ModeDanger, nil)
	assert.True(t, e.call("apply_changes", changes()).IsError, "an empty set")
}

func TestAFailureStopsItsClusterOnly(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	for _, c := range []string{"east", "west"} {
		e.cl[c].Add(fakecluster.NewObject("v1", "ConfigMap", "default", "old"))
	}
	e.answer = func(*agent.Approval) agent.Decision {
		e.cl["east"].Delete(deployGVR, "default", "api") // gone while the user was reading
		return agent.ApproveOnce
	}
	old := map[string]any{"resource": "configmaps", "name": "old"}
	res := e.call("apply_changes", changes(
		step("delete_resource", on("east", nil)), step("delete_resource", on("east", old)),
		step("delete_resource", on("west", nil)), step("delete_resource", on("west", old)),
	))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "2 of 4 changes made")
	assert.Contains(t, res.Text, "1. east: FAILED")
	assert.Contains(t, res.Text, "2. east: NOT RUN")
	assert.Contains(t, res.Text, "4. west: done")
	_, ok := e.cl["east"].Get(cmGVR, "default", "old")
	assert.True(t, ok, "what came after the failure was not run")
	_, ok = e.cl["west"].Get(cmGVR, "default", "old")
	assert.False(t, ok)
}

func TestTheBudgetCountsEveryChange(t *testing.T) {
	e := modeEnv(t, agent.ModeDanger, nil, func(o *tools.Options) { o.MaxWrites = 1 })
	res := e.call("apply_changes", changes(step("delete_resource", on("east", nil)), step("delete_resource", on("west", nil))))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "budget")
	assert.True(t, e.intact("east"))
	assert.True(t, e.intact("west"))
}

func TestWhatDoesNotChangeIsNotAskedAbout(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	same := step("scale", on("east", map[string]any{"replicas": 2}))
	res := e.call("apply_changes", changes(same))
	require.False(t, res.IsError, res.Text)
	assert.Empty(t, e.asked)

	res = e.call("apply_changes", changes(same, step("scale", on("west", map[string]any{"replicas": 3}))))
	require.False(t, res.IsError, res.Text)
	require.Len(t, e.asked, 1)
	assert.NotContains(t, e.asked[0].Detail, "east")
	assert.Contains(t, res.Text, "1. east: no change")
}

func TestALargeSetIsListedWhole(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	var cc []map[string]any
	for i := range 60 {
		name := fmt.Sprintf("cm-%02d", i)
		o := fakecluster.NewObject("v1", "ConfigMap", "default", name)
		o.Object["data"] = map[string]any{"k": "v"}
		e.cl["east"].Add(o)
		cc = append(cc, step("patch_resource", on("east", map[string]any{
			"resource": "configmaps", "name": name, "patch": `{"data":{"k":"` + strings.Repeat("x", 600) + `"}}`,
		})))
	}
	require.False(t, e.call("apply_changes", changes(cc...)).IsError)
	require.Len(t, e.asked, 1)
	for i := range 60 {
		assert.Contains(t, e.asked[0].Detail, fmt.Sprintf("%d. patch configmap default/cm-%02d", i+1, i))
	}
	assert.NotContains(t, e.asked[0].Detail, "cut")
	assert.Equal(t, 60, strings.Count(e.asked[0].Detail, "+  k: xxx"), "every diff is there")
}

// intact tells whether the deployment of a cluster is as it was made.
func (e *env) intact(cluster string) bool {
	_, ok := e.cl[cluster].Get(deployGVR, "default", "api")

	return ok && e.liveReplicas(cluster) == 2
}

// stageAll settles calls as the conversation does for a step.
func (e *env) stageAll(set agent.ToolSet, cc ...agent.ToolCall) []agent.ToolResult {
	e.t.Helper()
	ss := make([]agent.Staged, 0, len(cc))
	for _, c := range cc {
		require.True(e.t, agent.Stages(set, c), c.Name)
		ss = append(ss, agent.Stage(context.Background(), set, c))
	}

	return e.reg.Settle(ss)
}

func TestTheChangesOfAStepAreAskedAboutOnce(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	inner := serverTools("remote did it")
	set, err := agent.Join(agent.Named{Set: e.reg}, agent.Named{Prefix: "files", Set: e.reg.Guard("files", tools.ConfirmWrites, inner)})
	require.NoError(t, err)

	rr := e.stageAll(set,
		agenttest.Call("1", "scale", on("east", map[string]any{"replicas": 4})),
		agenttest.Call("2", "files_write", map[string]any{"path": "/x"}),
		agenttest.Call("3", "scale", on("west", map[string]any{"replicas": 5})),
		agenttest.Call("4", "scale", on("mars", map[string]any{"replicas": 5})),
	)
	require.Len(t, e.asked, 1)
	assert.Contains(t, e.asked[0].Detail, "run write of the server files")
	assert.Contains(t, e.asked[0].Detail, "replicas 2 → 5")
	assert.NotContains(t, e.asked[0].Detail, "mars")
	require.Len(t, rr, 4)
	assert.Equal(t, "1", rr[0].CallID)
	assert.Contains(t, rr[0].Text, "scaled")
	assert.Equal(t, "remote did it", rr[1].Text)
	assert.Equal(t, int64(5), e.liveReplicas("west"))
	assert.True(t, rr[3].IsError)
	assert.False(t, agent.Stages(set, agenttest.Call("5", "files_read", nil)), "it asks nothing")
	assert.False(t, agent.Stages(set, agenttest.Call("6", "list_clusters", nil)))
}

func TestTwoChangesToOneObjectInAStepAreShownAsTheyWillBe(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	rr := e.stageAll(e.reg,
		agenttest.Call("1", "scale", on("east", map[string]any{"replicas": 4})),
		agenttest.Call("2", "scale", on("east", map[string]any{"replicas": 6})),
	)
	require.Len(t, e.asked, 2)
	assert.Contains(t, e.asked[1].Summary, "replicas 4 → 6", "planned again after the first ran")
	assert.False(t, rr[1].IsError, rr[1].Text)
	assert.Equal(t, int64(6), e.liveReplicas("east"))

	e = modeEnv(t, agent.ModeSafety, nil)
	e.answer = func(*agent.Approval) agent.Decision { return agent.Deny }
	rr = e.stageAll(e.reg,
		agenttest.Call("1", "scale", on("east", map[string]any{"replicas": 4})),
		agenttest.Call("2", "scale", on("east", map[string]any{"replicas": 6})),
	)
	assert.Len(t, e.asked, 1, "a no is not followed by another question")
	assert.True(t, rr[1].IsError)
}

func TestACanceledSetSaysWhatWasMade(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	e := modeEnv(t, agent.ModeDanger, nil, func(o *tools.Options) {
		o.AllowExec, o.Exec = true, execFn(func() { cancel() })
	})
	raw, err := json.Marshal(changes(
		step("scale", on("east", map[string]any{"replicas": 4})),
		step("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"ls"}}),
		step("scale", on("west", map[string]any{"replicas": 4})),
	))
	require.NoError(t, err)
	res := e.reg.Call(ctx, agent.ToolCall{ID: "x", Name: "apply_changes", Args: raw})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "1. east: done")
	assert.Contains(t, res.Text, "3. west: NOT RUN")
	assert.Equal(t, int64(2), e.liveReplicas("west"))
}

func TestDescribeASet(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	act := e.reg.Describe(agenttest.Call("1", "apply_changes", changes(step("delete_resource", on("east", nil)), step("delete_resource", on("west", nil)))))
	assert.Equal(t, agent.Action{Verb: "delete", Object: "2 changes", Clusters: []string{"east", "west"}, Mutating: true}, act)
	act = e.reg.Describe(agent.ToolCall{Name: "apply_changes", Args: []byte(`{"chan`)})
	assert.True(t, act.Mutating)
}

// execFn is an executor that only calls a function.
type execFn func()

func (f execFn) Exec(context.Context, client.Connection, string, string, string, []string, io.Writer, io.Writer) (int, error) {
	f()

	return 0, nil
}
