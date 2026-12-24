// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/tools"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/fraser-isbester/scry/internal/ui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const reportBug = "report_bug"

type filedBug struct{ title, body string }

// bugTools are the report_bug tools of a registry, and what they filed.
func bugTools(e *env, url string, err error) (*tools.ReportBugTools, *[]filedBug) {
	var filed []filedBug

	return tools.NewReportBugToolsWithRunner(e.reg, func(_ context.Context, title, body string) (string, error) {
		filed = append(filed, filedBug{title, body})

		return url, err
	}), &filed
}

func bugCall(t *testing.T, title, body string) agent.ToolCall {
	t.Helper()
	args, err := json.Marshal(map[string]string{"title": title, "body": body})
	require.NoError(t, err)

	return agent.ToolCall{ID: "call-1", Name: reportBug, Args: args}
}

func TestReportBugSpec(t *testing.T) {
	rt, _ := bugTools(setup(t, nil, []string{"east"}), "", nil)
	specs := rt.Specs()
	require.Len(t, specs, 1)
	assert.Equal(t, reportBug, specs[0].Name)
	assert.True(t, specs[0].Mutating)

	c := bugCall(t, "Pods view panics", "Steps...")
	act := rt.Describe(c)
	assert.Equal(t, reportBug, act.Verb)
	assert.Equal(t, "Pods view panics", act.Object)
	assert.True(t, act.Mutating)
	assert.True(t, agent.Stages(rt, c))
}

// An issue is public: no mode, and no trust in a cluster, files one unasked.
func TestReportBugAsksInEveryMode(t *testing.T) {
	for _, m := range []agent.Mode{agent.ModeSafety, agent.ModeAuto, agent.ModeDanger} {
		t.Run(m.String(), func(t *testing.T) {
			e := setup(t, func(o *tools.Options) { o.Writes = true }, []string{"east"})
			require.NoError(t, e.reg.SetMode(m))
			rt, filed := bugTools(e, "https://github.com/Fraser-Isbester/scry/issues/99\n", nil)
			e.answer = func(*agent.Approval) agent.Decision {
				assert.Empty(t, *filed, "nothing is filed before the answer")

				return agent.ApproveOnce
			}

			res := rt.Call(context.Background(), bugCall(t, "Crash in pods view", "## Summary\nOn <cluster>."))
			require.False(t, res.IsError, res.Text)
			assert.Equal(t, "call-1", res.CallID)
			assert.Contains(t, res.Text, "/issues/99")
			assert.Equal(t, []filedBug{{"Crash in pods view", "## Summary\nOn <cluster>."}}, *filed)

			require.Len(t, e.asked, 1)
			a := e.asked[0]
			assert.False(t, a.CanTrust)
			assert.Contains(t, a.Summary, "PUBLIC")
			assert.Contains(t, a.Detail, "Crash in pods view")
			assert.Contains(t, a.Detail, "## Summary\nOn <cluster>.")

			last := e.audit.last()
			assert.Equal(t, reportBug, last.Tool)
			assert.Equal(t, tools.ByUser, last.DecidedBy)
			assert.Equal(t, tools.OutcomeOK, last.Outcome)
		})
	}
}

func TestReportBugIsNotFiledWithoutAYes(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	e.answer = func(*agent.Approval) agent.Decision { return agent.Deny }
	rt, filed := bugTools(e, "", nil)
	res := rt.Call(context.Background(), bugCall(t, "a", "b"))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "denied")
	assert.Empty(t, *filed)
	assert.Equal(t, tools.OutcomeDenied, e.audit.last().Outcome)

	none := setup(t, func(o *tools.Options) { o.Approver = nil }, []string{"east"})
	rt, filed = bugTools(none, "", nil)
	res = rt.Call(context.Background(), bugCall(t, "a", "b"))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "nobody is available to approve")
	assert.Empty(t, *filed)
}

// The user approves the text that is filed, not one with credentials in it.
func TestReportBugShowsAndFilesTheSameScrubbedText(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	rt, filed := bugTools(e, "", nil)
	res := rt.Call(context.Background(), bugCall(t, "Login fails", "log:\nclient-key-data: "+privateKey+"\nend"))
	require.False(t, res.IsError, res.Text)
	require.Len(t, *filed, 1)
	require.Len(t, e.asked, 1)
	assert.NotContains(t, (*filed)[0].body, privateKey)
	assert.NotContains(t, e.asked[0].Detail, privateKey)
	assert.Contains(t, e.asked[0].Detail, (*filed)[0].body)
}

func TestReportBugFallsBackToTheText(t *testing.T) {
	rt, _ := bugTools(setup(t, nil, []string{"east"}), "", errors.New("gh: not logged in"))
	res := rt.Call(context.Background(), bugCall(t, "Filter bar freezes", "### Steps\n1. Type `/foo`"))
	assert.False(t, res.IsError, "the report is still of use")
	assert.Contains(t, res.Text, "gh: not logged in")
	assert.Contains(t, res.Text, "https://github.com/Fraser-Isbester/scry/issues/new")
	assert.Contains(t, res.Text, "## Filter bar freezes")
	assert.Contains(t, res.Text, "### Steps\n1. Type `/foo`")
}

func TestReportBugValidation(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	rt, filed := bugTools(e, "", nil)
	for args, want := range map[string]string{
		`{"body":"details"}`:       "title is required",
		`{"title":"bug"}`:          "body is required",
		`{"title":" ","body":"b"}`: "title is required",
		`{"title":1}`:              "invalid arguments",
	} {
		res := rt.Call(context.Background(), agent.ToolCall{Name: reportBug, Args: json.RawMessage(args)})
		assert.True(t, res.IsError, args)
		assert.Contains(t, res.Text, want)
	}
	res := rt.Call(context.Background(), agent.ToolCall{Name: "other_tool"})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "unknown tool")
	assert.Empty(t, *filed)
	assert.Empty(t, e.asked, "what cannot be filed is not asked about")
}

// Whatever shows the approval, a dialog or a session log that redacts again,
// shows all of the text that is filed.
func TestReportBugFilesNothingThatIsNotShown(t *testing.T) {
	e := setup(t, nil, []string{"east"})
	e.answer = func(*agent.Approval) agent.Decision { return agent.ApproveOnce }
	rt, filed := bugTools(e, "", nil)
	key := "sk-ant-" + "api03-abcdef1234567890"
	res := rt.Call(context.Background(), bugCall(t,
		"Crash "+key,
		"one\r\ntwo \x1b]hidden\u202e tail\u200b\U000e0041\n\tkey sk-ant-\u200bapi03-abcdef1234567890"))
	require.False(t, res.IsError, res.Text)

	require.Len(t, *filed, 1)
	f := (*filed)[0]
	assert.NotContains(t, f.title+f.body, "abcdef1234567890")
	assert.Contains(t, f.body, "one\ntwo ]hidden tail\n\tkey ")
	detail := e.asked[0].Detail
	assert.Contains(t, detail, f.title)
	assert.Contains(t, detail, f.body)
	assert.Equal(t, detail, sessionlog.RedactSecrets(detail), "redacted again, it is the same")
	assert.Equal(t, strings.ReplaceAll(detail, "\t", "    "), ui.PlainText(detail), "nothing is hidden")
}

func TestReportBugNeedsAnAuditLog(t *testing.T) {
	e := setup(t, func(o *tools.Options) { o.Auditor = nil }, []string{"east"})
	e.answer = func(*agent.Approval) agent.Decision { return agent.ApproveOnce }
	rt, filed := bugTools(e, "", nil)
	res := rt.Call(context.Background(), bugCall(t, "a", "b"))
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "audit log")
	assert.Empty(t, *filed)
	assert.Empty(t, e.asked)
}
