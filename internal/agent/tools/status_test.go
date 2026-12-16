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
)

// The fake clusters take a status with the object, like a custom resource
// without a status subresource.
func TestAStatusTheRequestChangesIsShown(t *testing.T) {
	manifest := func(name string) map[string]any {
		return map[string]any{"cluster": "east", "manifest": "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: " + name + "\n  namespace: default\nstatus:\n  phase: Approved\n"}
	}
	for name, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"with-a-label": {"patch_resource", on("east", map[string]any{"patch": `{"metadata":{"labels":{"a":"b"}},"status":{"phase":"Approved"}}`})},
		"alone":        {"patch_resource", on("east", map[string]any{"patch": `{"status":{"phase":"Approved"}}`})},
		"json":         {"patch_resource", on("east", map[string]any{"type": "json", "patch": `[{"op":"add","path":"/status","value":{"phase":"Approved"}}]`})},
		"apply":        {"apply_manifest", manifest("api")},
		"create":       {"apply_manifest", manifest("new")},
	} {
		t.Run(name, func(t *testing.T) {
			g := saying(tools.Verdict{}, nil)
			e := modeEnv(t, agent.ModeAuto, g)
			res := e.call(c.tool, c.args)
			require.False(t, res.IsError, res.Text)
			require.Len(t, e.asked, 1, res.Text)
			assert.Contains(t, e.asked[0].Detail, "phase: Approved")
			assert.Contains(t, g.seen[0][0].Detail, "phase: Approved")
		})
	}
}

// What a controller writes between the two looks of a plan is not the request's.
func TestAStatusThatMovesByItselfIsNotShown(t *testing.T) {
	for name, c := range deployWrites {
		t.Run(name, func(t *testing.T) {
			e := modeEnv(t, agent.ModeSafety, nil)
			once := false
			e.cl["east"].OnRequest(func(r fakecluster.Request) {
				if strings.Contains(r.RawQuery, "dryRun") && !once {
					once = true
					e.progress()
				}
			})
			res := e.call(c.tool, c.args)
			require.False(t, res.IsError, res.Text)
			require.True(t, once)
			require.Len(t, e.asked, 1)
			assert.NotContains(t, e.asked[0].Detail, "observedGeneration")
		})
	}
	e := modeEnv(t, agent.ModeSafety, nil)
	once := false
	e.cl["east"].OnRequest(func(r fakecluster.Request) {
		if strings.Contains(r.RawQuery, "dryRun") && !once {
			once = true
			e.progress()
		}
	})
	res := e.call("patch_resource", on("east", map[string]any{"patch": `{"spec":{"replicas":2}}`}))
	assert.Contains(t, res.Text, "nothing to change")
	assert.Empty(t, e.asked)
}
