// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReportBugToolsSpec(t *testing.T) {
	rt := NewReportBugToolsWithRunner(nil)
	specs := rt.Specs()
	require.Len(t, specs, 1)
	assert.Equal(t, "report_bug", specs[0].Name)
	assert.False(t, specs[0].Mutating)

	args, err := json.Marshal(reportBugArgs{Title: "Pods view panics on empty cluster", Body: "Steps..."})
	require.NoError(t, err)
	act := rt.Describe(agent.ToolCall{Name: "report_bug", Args: args})
	assert.Equal(t, "report_bug", act.Verb)
	assert.Equal(t, "Pods view panics on empty cluster", act.Object)
}

func TestReportBugToolsSuccess(t *testing.T) {
	var gotTitle, gotBody string
	rt := NewReportBugToolsWithRunner(func(_ context.Context, title, body string) (string, error) {
		gotTitle, gotBody = title, body

		return "https://github.com/Fraser-Isbester/bosun/issues/99\n", nil
	})

	args, err := json.Marshal(reportBugArgs{
		Title: "Crash in pods view",
		Body:  "## Summary\nRepro on <cluster>/<namespace>.",
	})
	require.NoError(t, err)

	res := rt.Call(context.Background(), agent.ToolCall{
		ID:   "call-1",
		Name: "report_bug",
		Args: args,
	})
	assert.False(t, res.IsError)
	assert.Equal(t, "call-1", res.CallID)
	assert.Equal(t, "Crash in pods view", gotTitle)
	assert.Equal(t, "## Summary\nRepro on <cluster>/<namespace>.", gotBody)
	assert.Contains(t, res.Text, "https://github.com/Fraser-Isbester/bosun/issues/99")
}

func TestReportBugToolsFallbackOnError(t *testing.T) {
	rt := NewReportBugToolsWithRunner(func(_ context.Context, _, _ string) (string, error) {
		return "", errors.New("gh: not logged in")
	})

	args, err := json.Marshal(reportBugArgs{
		Title: "Filter bar freezes",
		Body:  "### Steps\n1. Open pods on `<cluster>`\n2. Type `/foo`",
	})
	require.NoError(t, err)

	res := rt.Call(context.Background(), agent.ToolCall{
		ID:   "call-2",
		Name: "report_bug",
		Args: args,
	})
	assert.False(t, res.IsError, "fallback should return formatted report cleanly without failing the turn")
	assert.Contains(t, res.Text, "gh: not logged in")
	assert.Contains(t, res.Text, "https://github.com/Fraser-Isbester/bosun/issues/new")
	assert.Contains(t, res.Text, "## Filter bar freezes")
	assert.Contains(t, res.Text, "### Steps\n1. Open pods on `<cluster>`\n2. Type `/foo`")
}

func TestReportBugToolsValidation(t *testing.T) {
	called := false
	rt := NewReportBugToolsWithRunner(func(_ context.Context, _, _ string) (string, error) {
		called = true

		return "", nil
	})

	t.Run("missing title", func(t *testing.T) {
		res := rt.Call(context.Background(), agent.ToolCall{
			ID:   "c1",
			Name: "report_bug",
			Args: json.RawMessage(`{"body":"details"}`),
		})
		assert.True(t, res.IsError)
		assert.Contains(t, res.Text, "title is required")
	})

	t.Run("missing body", func(t *testing.T) {
		res := rt.Call(context.Background(), agent.ToolCall{
			ID:   "c2",
			Name: "report_bug",
			Args: json.RawMessage(`{"title":"bug"}`),
		})
		assert.True(t, res.IsError)
		assert.Contains(t, res.Text, "body is required")
	})

	t.Run("unknown tool", func(t *testing.T) {
		res := rt.Call(context.Background(), agent.ToolCall{
			ID:   "c3",
			Name: "other_tool",
		})
		assert.True(t, res.IsError)
		assert.Contains(t, res.Text, "unknown tool")
	})

	assert.False(t, called)
}
