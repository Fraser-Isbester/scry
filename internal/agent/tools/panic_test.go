// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A panic while deciding is neither an approval nor the end of bosun.
func TestAPanicWhileDecidingChangesNothing(t *testing.T) {
	badGate := &gate{say: func([]tools.Proposal) (tools.Verdict, error) { panic("gate") }}
	badApprover := func(o *tools.Options) {
		o.Approver = agenttest.ApproverFunc(func(context.Context, *agent.Approval) (agent.Decision, error) { panic("approver") })
	}
	calls := map[string]struct {
		tool    string
		args    map[string]any
		records int
	}{
		"single": {"delete_resource", deleteEast, 1},
		"set":    {"apply_changes", changes(step("delete_resource", on("east", nil)), step("delete_resource", on("west", nil))), 3},
	}
	for name, c := range calls {
		for who, e := range map[string]*env{
			"gatekeeper": modeEnv(t, agent.ModeAuto, badGate),
			"approver":   modeEnv(t, agent.ModeSafety, nil, badApprover),
		} {
			t.Run(name+"-"+who, func(t *testing.T) {
				var res agent.ToolResult
				require.NotPanics(t, func() { res = e.call(c.tool, c.args) })
				assert.True(t, res.IsError)
				assert.Contains(t, res.Text, "internal error")
				assert.True(t, e.intact("east"))
				assert.True(t, e.intact("west"))
				require.Len(t, e.audit.records(), c.records)
				for _, rec := range e.audit.records() {
					assert.Equal(t, tools.OutcomeError, rec.Outcome, rec.Tool)
					assert.Equal(t, tools.DecisionNA, rec.Decision, rec.Tool)
				}
			})
		}
	}
}

func TestWhatADenialDropsIsAudited(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.answer = func(*agent.Approval) agent.Decision { return agent.Deny }
	rr := e.stageAll(e.reg,
		agenttest.Call("1", "scale", on("east", map[string]any{"replicas": 4})),
		agenttest.Call("2", "scale", on("east", map[string]any{"replicas": 6})),
	)
	require.Len(t, rr, 2)
	recs := e.audit.records()
	require.Len(t, recs, 2, "one record per change")
	assert.Equal(t, tools.OutcomeDenied, recs[0].Outcome)
	assert.Equal(t, tools.OutcomeSkipped, recs[1].Outcome)
	assert.Contains(t, recs[1].Reason, "denied")
}
