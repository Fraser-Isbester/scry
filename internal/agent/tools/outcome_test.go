// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
)

// However long the names are, what became of each change is told.
func TestTheOutcomeOfEveryChangeSurvivesTheCap(t *testing.T) {
	for _, limit := range []int{tools.DefaultMaxResultBytes, 600} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			e := modeEnv(t, agent.ModeSafety, nil, func(o *tools.Options) { o.MaxResultBytes = limit })
			name := func(i int) string { return fmt.Sprintf("%03d-%s", i, strings.Repeat("x", 249)) }
			var cc []map[string]any
			for i := range 200 {
				cluster := "east"
				if i%2 == 1 {
					cluster = "west"
				}
				e.cl[cluster].Add(fakecluster.NewObject("v1", "ConfigMap", "default", name(i)))
				cc = append(cc, step("delete_resource", map[string]any{"cluster": cluster, "resource": "configmaps", "name": name(i), "namespace": "default"}))
			}
			e.answer = func(*agent.Approval) agent.Decision {
				e.cl["east"].Delete(cmGVR, "default", name(150))
				return agent.ApproveOnce
			}
			res := e.call("apply_changes", changes(cc...))
			assert.True(t, res.IsError)
			assert.True(t, res.Truncated)
			assert.Contains(t, res.Text, "175 of 200 changes made")
			assert.Contains(t, res.Text, "\nFAILED: 151\n")
			assert.Contains(t, res.Text, "\nNOT RUN: 153, 155, 157")
			assert.Contains(t, res.Text, "197, 199\n")
			assert.Contains(t, res.Text, "\ndone: 1-150, 152, 154")
			assert.Less(t, strings.Index(res.Text, "FAILED: 151"), 2000, "where no other cap cuts it")
			if limit > 600 {
				assert.Contains(t, res.Text, "151. east: FAILED: cluster", "why it failed")
			}
			assert.LessOrEqual(t, len(res.Text), limit+2000)
		})
	}
}
