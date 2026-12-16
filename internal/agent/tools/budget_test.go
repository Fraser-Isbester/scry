// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangesOfOtherServersUseUpTheBudget(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil, func(o *tools.Options) { o.MaxWrites = 1 })
	files := e.reg.Guard("files", tools.ConfirmAlways, serverTools("content"))
	call := func(tool string) agent.ToolResult {
		return files.Call(context.Background(), stepCall("1", tool, map[string]any{}))
	}
	assert.False(t, call("read").IsError)
	assert.False(t, call("write").IsError)
	res := call("write")
	assert.True(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "budget")
	assert.True(t, e.call("scale", scaleEast).IsError, "there is one budget")
	assert.False(t, call("read").IsError)
}

// The budget is of changes: a tool that only reads may ask, and costs nothing.
func TestReadsThatAskAreNotInTheBudget(t *testing.T) {
	read := func(e *env) agent.ToolSet { return e.reg.Guard("files", tools.ConfirmAlways, serverTools("content")) }
	budget := func(o *tools.Options) { o.MaxWrites = 1 }

	e := modeEnv(t, agent.ModeSafety, nil, budget)
	require.False(t, e.call("scale", scaleEast).IsError)
	res := read(e).Call(context.Background(), stepCall("1", "read", map[string]any{}))
	assert.False(t, res.IsError, res.Text)
	res = read(e).Call(context.Background(), stepCall("2", "write", map[string]any{}))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "budget")

	e = modeEnv(t, agent.ModeSafety, nil, budget)
	set, err := agent.Join(agent.Named{Set: e.reg}, agent.Named{Prefix: "files", Set: read(e)})
	require.NoError(t, err)
	for _, r := range e.stageAll(set, stepCall("1", "files_read", map[string]any{}), stepCall("2", "scale", scaleEast)) {
		assert.False(t, r.IsError, r.Text)
	}
	assert.Equal(t, int64(3), e.liveReplicas("east"))
}
