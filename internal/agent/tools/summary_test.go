// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const lastAppliedKey = "kubectl.kubernetes.io/last-applied-configuration"

// A summary reaches the gatekeeper, which may see no Secret value: it names what
// changes, and leaves the values to the redacted detail.
func TestASummaryHoldsNoValues(t *testing.T) {
	copied := `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"db"},"data":{"password":"` + b64(newValue) + `"}}`
	for _, kind := range []string{"secrets", "configmaps"} {
		for _, reveal := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-reveal=%t", kind, reveal), func(t *testing.T) {
				g := saying(tools.Verdict{}, nil)
				e := modeEnv(t, agent.ModeAuto, g, func(o *tools.Options) { o.RevealSecrets = reveal })
				e.cl["east"].Add(opaque())
				e.cl["east"].Add(fakecluster.NewObject("v1", "ConfigMap", "default", "db"))
				res := e.call("annotate_resource", map[string]any{
					"cluster": "east", "resource": kind, "name": "db", "namespace": "default", "set": map[string]string{lastAppliedKey: copied, "team": "blue"},
				})
				require.False(t, res.IsError, res.Text)
				require.Len(t, g.seen, 1)
				sent, err := json.Marshal(g.seen)
				require.NoError(t, err)
				audit, err := json.Marshal(e.audit.records())
				require.NoError(t, err)
				for where, text := range map[string]string{"gatekeeper": string(sent), "summary": e.asked[0].Summary, "audit": string(audit), "model": res.Text} {
					assert.NotContains(t, text, b64(newValue), where)
				}
				assert.Contains(t, e.asked[0].Summary, lastAppliedKey)
				assert.Contains(t, e.asked[0].Detail, "team: blue", "the values are in the detail")
				assert.Contains(t, e.asked[0].Detail, "metadata.annotations."+lastAppliedKey, "that it changes is said")
			})
		}
	}
}

// The audit log never holds arguments, and those of a command may be a password.
func TestTheAuditLogNamesTheProgramOnly(t *testing.T) {
	fx := &fakeExec{}
	e := modeEnv(t, agent.ModeSafety, nil, func(o *tools.Options) { o.AllowExec, o.Exec = true, fx })
	run := map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"mysql", "-phunter2"}}
	require.False(t, e.call("exec", run).IsError)
	require.False(t, e.call("apply_changes", changes(step("exec", run))).IsError)
	raw, err := json.Marshal(e.audit.records())
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hunter2")
	assert.Contains(t, string(raw), "default/web-east: mysql")
	assert.Contains(t, e.asked[0].Action.Object, "-phunter2", "the user sees the whole command")
}
