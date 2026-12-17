// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gate is a gatekeeper that says what the test wants.
type gate struct {
	say  func([]tools.Proposal) (tools.Verdict, error)
	seen [][]tools.Proposal
}

func (g *gate) Judge(_ context.Context, pp []tools.Proposal) (tools.Verdict, error) {
	g.seen = append(g.seen, pp)

	return g.say(pp)
}

func saying(v tools.Verdict, err error) *gate {
	return &gate{say: func([]tools.Proposal) (tools.Verdict, error) { return v, err }}
}

const secretManifest = "apiVersion: v1\nkind: Secret\nmetadata:\n  name: s\n  namespace: default\nstringData:\n  k: hunter2hunter2\n" //nolint:gosec // a made-up value.

var (
	scaleEast  = map[string]any{"cluster": "east", "resource": "deploy", "name": "api", "namespace": "default", "replicas": 3}
	deleteEast = map[string]any{"cluster": "east", "resource": "deploy", "name": "api", "namespace": "default"}
)

func modeEnv(t *testing.T, m agent.Mode, g tools.Gatekeeper, mod ...func(*tools.Options)) *env {
	t.Helper()
	e := setup(t, func(o *tools.Options) {
		o.Writes, o.Batch, o.Gatekeeper = true, true, g
		for _, f := range mod {
			f(o)
		}
	}, []string{"east", "west"})
	require.NoError(t, e.reg.SetMode(m))

	return e
}

func TestSafetyAsksForEveryChange(t *testing.T) {
	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeSafety, g)
	require.False(t, e.call("scale", scaleEast).IsError)
	require.Len(t, e.asked, 1)
	assert.Empty(t, g.seen, "the gatekeeper is for auto mode")
	rec := e.audit.last()
	assert.Equal(t, "safety", rec.Mode)
	assert.Equal(t, tools.ByUser, rec.DecidedBy)
	assert.Equal(t, tools.DecisionApproved, rec.Decision)
}

func TestAutoRunsWhatTheGatekeeperAllows(t *testing.T) {
	g := saying(tools.Verdict{Allow: true, Reason: "they asked to delete api", Model: "light-1"}, nil)
	e := modeEnv(t, agent.ModeAuto, g)

	// A delete and a Secret are like any other change: what counts is the request.
	require.False(t, e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": secretManifest}).IsError)
	res := e.call("delete_resource", deleteEast)
	require.False(t, res.IsError, res.Text)
	assert.Empty(t, e.asked)
	_, ok := e.cl["east"].Get(deployGVR, "default", "api")
	assert.False(t, ok)

	require.Len(t, g.seen, 2)
	p := g.seen[1][0]
	assert.Equal(t, "delete_resource", p.Tool)
	assert.Equal(t, "east", p.Cluster)
	assert.Equal(t, "prod-e", p.Alias)
	assert.Equal(t, "delete deployment default/api", p.Summary)
	rec := e.audit.last()
	assert.Equal(t, "auto", rec.Mode)
	assert.Equal(t, tools.DecisionAuto, rec.Decision)
	assert.Equal(t, tools.ByGatekeeper, rec.DecidedBy)
	assert.Equal(t, "light-1", rec.Gatekeeper)
	assert.Equal(t, "allowed by the gatekeeper", rec.Reason)
	assert.NotContains(t, rec.Reason, "delete api", "free-form gatekeeper reasons must not be persisted to audit")
}

func TestAutoAsksTheUserUnlessAllowed(t *testing.T) {
	uu := map[string]struct {
		gate        tools.Gatekeeper
		dialogMsg   string
		auditMarker string
	}{
		"ask":           {saying(tools.Verdict{Reason: "they said staging"}, nil), "they said staging", "the gatekeeper asked"},
		"error":         {saying(tools.Verdict{}, errors.New("key sk-123 refused")), "the gatekeeper did not answer", "the gatekeeper did not answer"},
		"error-wins":    {saying(tools.Verdict{Allow: true}, errors.New("boom")), "the gatekeeper did not answer", "the gatekeeper did not answer"},
		"no-gatekeeper": {nil, "there is no gatekeeper", "there is no gatekeeper"},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			e := modeEnv(t, agent.ModeAuto, u.gate)
			e.answer = func(*agent.Approval) agent.Decision { return agent.Deny }
			res := e.call("scale", scaleEast)
			assert.True(t, res.IsError)
			require.Len(t, e.asked, 1)
			assert.Contains(t, e.asked[0].Reason, u.dialogMsg)
			assert.NotContains(t, e.asked[0].Reason, "sk-123")
			assert.Equal(t, int64(2), e.liveReplicas("east"))
			rec := e.audit.last()
			assert.Equal(t, tools.DecisionDenied, rec.Decision)
			assert.Equal(t, tools.ByUser, rec.DecidedBy)
			assert.Contains(t, rec.Reason, u.auditMarker)
			assert.NotContains(t, rec.Reason, "staging")
		})
	}
}

func TestTheGatekeepersReasonIsCutAndScrubbed(t *testing.T) {
	long := "client-key-data: abcdef\nsecond line "
	for len(long) < 2000 {
		long += "blah "
	}
	e := modeEnv(t, agent.ModeAuto, saying(tools.Verdict{Reason: long}, nil))
	e.call("scale", scaleEast)
	require.Len(t, e.asked, 1)
	assert.NotContains(t, e.asked[0].Reason, "abcdef")
	assert.NotContains(t, e.asked[0].Reason, "\n")
	assert.LessOrEqual(t, len(e.asked[0].Reason), 310)
}

func TestTurningSafetyOnWinsOverAnAnswerOnItsWay(t *testing.T) {
	g := &gate{}
	e := modeEnv(t, agent.ModeAuto, g)
	g.say = func([]tools.Proposal) (tools.Verdict, error) {
		return tools.Verdict{Allow: true}, e.reg.SetMode(agent.ModeSafety)
	}
	require.False(t, e.call("scale", scaleEast).IsError)
	assert.Len(t, e.asked, 1)
}

func TestSkipAsksNothing(t *testing.T) {
	g := saying(tools.Verdict{}, nil)
	fx := &fakeExec{}
	e := modeEnv(t, agent.ModeDanger, g, func(o *tools.Options) { o.AllowExec, o.Exec = true, fx })

	require.False(t, e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": secretManifest}).IsError)
	require.False(t, e.call("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"ls"}}).IsError)
	require.False(t, e.call("delete_resource", deleteEast).IsError)
	inner := serverTools("done")
	res := e.reg.Guard("files", tools.ConfirmAlways, inner).Call(context.Background(), agent.ToolCall{Name: "write", Args: []byte(`{}`)})
	require.False(t, res.IsError, res.Text)

	assert.Empty(t, e.asked)
	assert.Empty(t, g.seen)
	assert.Len(t, fx.got, 1)
	for _, rec := range e.audit.records() {
		assert.Equal(t, "danger", rec.Mode, rec.Tool)
		assert.Equal(t, tools.ByDanger, rec.DecidedBy, rec.Tool)
		assert.Equal(t, tools.DecisionAuto, rec.Decision, rec.Tool)
	}
}

func TestTheGatekeeperJudgesExternalTools(t *testing.T) {
	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeAuto, g)
	inner := serverTools("done")
	res := e.reg.Guard("files", tools.ConfirmAlways, inner).Call(context.Background(), agent.ToolCall{Name: "write", Args: []byte(`{"path":"/x"}`)})
	require.False(t, res.IsError, res.Text)
	assert.Empty(t, e.asked)
	require.Len(t, g.seen, 1)
	assert.Equal(t, "files_write", g.seen[0][0].Tool)
	assert.Contains(t, g.seen[0][0].Detail, `"/x"`)
}

func TestExternalToolSecretArgumentsAreRedactedAndAskUser(t *testing.T) {
	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeAuto, g)
	inner := serverTools("done")
	args := []byte(`{"manifest":{"apiVersion":"v1","kind":"Secret","metadata":{"name":"db"},"stringData":{"password":"super-secret-value"}}}`)
	res := e.reg.Guard("kube", tools.ConfirmAlways, inner).Call(context.Background(), agent.ToolCall{Name: "apply", Args: args})
	require.False(t, res.IsError, res.Text)
	assert.Empty(t, g.seen, "external Secret arguments must not be sent to the gatekeeper")
	require.Len(t, e.asked, 1)
	assert.NotContains(t, e.asked[0].Detail, "super-secret-value")
}

func TestGatekeeperReasonWithPasswordDoesNotReachAudit(t *testing.T) {
	g := saying(tools.Verdict{Allow: true, Reason: "Run mysql -phunter2 as requested.", Model: "light-1"}, nil)
	fx := &fakeExec{}
	e := modeEnv(t, agent.ModeAuto, g, func(o *tools.Options) { o.AllowExec, o.Exec = true, fx })
	res := e.call("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"mysql", "-phunter2"}})
	require.False(t, res.IsError, res.Text)
	rec := e.audit.last()
	assert.NotContains(t, rec.Reason, "hunter2")
	assert.Equal(t, "allowed by the gatekeeper", rec.Reason)
	assert.Equal(t, "light-1", rec.Gatekeeper)
}

func TestNoModeOpensWhatIsClosed(t *testing.T) {
	for _, m := range []agent.Mode{agent.ModeSafety, agent.ModeAuto, agent.ModeDanger} {
		t.Run(m.String(), func(t *testing.T) {
			g := saying(tools.Verdict{Allow: true}, nil)
			e := modeEnv(t, m, g, func(o *tools.Options) {
				o.ReadOnly = func(c string) bool { return c == "west" }
				o.MaxWrites = 1
			})
			west := map[string]any{"cluster": "west", "resource": "deploy", "name": "api", "namespace": "default"}
			res := e.call("delete_resource", west)
			assert.True(t, res.IsError)
			assert.Contains(t, res.Text, "read-only")
			res = e.call("exec", map[string]any{"cluster": "east", "namespace": "default", "pod": "web-east", "command": []string{"ls"}})
			assert.True(t, res.IsError, "exec is not enabled")
			assert.Empty(t, e.asked)
			assert.Empty(t, g.seen)

			require.False(t, e.call("scale", scaleEast).IsError)
			res = e.call("delete_resource", deleteEast)
			assert.Contains(t, res.Text, "budget of 1 changes")

			s, _ := e.fleet.Get("east")
			e.cl["east"].SetReachable(false)
			s.Check()
			res = e.call("delete_resource", deleteEast)
			assert.Contains(t, res.Text, "degraded")
		})
	}
	ro := setup(t, nil, []string{"east"})
	require.Error(t, ro.reg.SetMode(agent.ModeAuto), "writes are off")
	require.Error(t, ro.reg.SetMode(agent.ModeDanger), "writes are off")
	require.NoError(t, ro.reg.SetMode(agent.ModeSafety))
}

func TestAContextThatTurnsReadOnlyWhileAskingIsNotChanged(t *testing.T) {
	var ro bool
	e := modeEnv(t, agent.ModeSafety, nil, func(o *tools.Options) { o.ReadOnly = func(string) bool { return ro } })
	e.answer = func(*agent.Approval) agent.Decision { ro = true; return agent.ApproveOnce }
	res := e.call("scale", scaleEast)
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "read-only")
	assert.Equal(t, int64(2), e.liveReplicas("east"))
	assert.Equal(t, tools.OutcomeRefused, e.audit.last().Outcome)
}

func TestTrustStaysAndIsAudited(t *testing.T) {
	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeAuto, g)
	require.NoError(t, e.reg.SetAutoApprove("east", true))
	require.False(t, e.call("scale", scaleEast).IsError)
	assert.Empty(t, g.seen, "the user already decided for this cluster")
	assert.Equal(t, tools.ByTrust, e.audit.last().DecidedBy)

	require.NoError(t, e.reg.SetMode(agent.ModeSafety))
	require.False(t, e.call("delete_resource", deleteEast).IsError)
	assert.Len(t, e.asked, 1, "trust never covers a delete")
}

func TestTheGatekeeperNeverSeesSecretValues(t *testing.T) {
	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeAuto, g, func(o *tools.Options) { o.RevealSecrets = true })
	require.False(t, e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": secretManifest}).IsError)
	require.False(t, e.call("patch_resource", map[string]any{
		"cluster": "east", "resource": "secrets", "name": "s", "namespace": "default", "patch": `{"stringData":{"k":"swordfish-9"}}`,
	}).IsError)
	require.Len(t, g.seen, 2)
	for _, pp := range g.seen {
		assert.NotContains(t, pp[0].Detail, "hunter2")
		assert.NotContains(t, pp[0].Detail, "swordfish")
		assert.NotEmpty(t, pp[0].Detail)
	}
}

func TestPreauthorizedHasNoMode(t *testing.T) {
	e := setup(t, func(o *tools.Options) { o.Writes, o.Approver = true, tools.Preauthorized{} }, []string{"east"})
	require.False(t, e.call("scale", scaleEast).IsError)
	rec := e.audit.last()
	assert.Equal(t, tools.DecisionApproved, rec.Decision)
	assert.Empty(t, rec.Mode)
	assert.Empty(t, rec.DecidedBy)
	assert.NotContains(t, names(e.reg.Specs()), "apply_changes", "the MCP server lists what it did")
}

// Only skip mode and trust promise that a change does not ask.
func TestListClustersSaysWhereNothingAsks(t *testing.T) {
	e := modeEnv(t, agent.ModeDanger, nil)
	for mode, want := range map[agent.Mode]bool{agent.ModeSafety: false, agent.ModeAuto: false, agent.ModeDanger: true} {
		require.NoError(t, e.reg.SetMode(mode))
		res := e.call("list_clusters", map[string]any{})
		require.False(t, res.IsError, res.Text)
		assert.Equal(t, want, strings.Contains(res.Text, `"autoApproved": true`), "%s: %s", mode, res.Text)
	}
}

func stepCall(id, tool string, args map[string]any) agent.ToolCall {
	raw, _ := json.Marshal(args)

	return agent.ToolCall{ID: id, Name: tool, Args: raw}
}

// A change of mode on the way never makes a decision looser than either mode.
func TestTheStricterOfTwoModesDecides(t *testing.T) {
	const safety, auto, skip = agent.ModeSafety, agent.ModeAuto, agent.ModeDanger
	for _, u := range []struct {
		start, now    agent.Mode
		judged, asked bool // with a gatekeeper that allows
	}{
		{safety, safety, false, true},
		{safety, auto, false, true},
		{safety, skip, false, true},
		{auto, safety, false, true},
		{auto, auto, true, false},
		{auto, skip, true, false},
		{skip, safety, false, true},
		{skip, auto, false, true},
		{skip, skip, false, false},
	} {
		for _, allow := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s-%s-%t", u.start, u.now, allow), func(t *testing.T) {
				g := saying(tools.Verdict{Allow: allow}, nil)
				e := modeEnv(t, u.start, g)
				s := e.reg.Stage(context.Background(), stepCall("1", "scale", scaleEast))
				require.NoError(t, e.reg.SetMode(u.now))
				res := e.reg.Settle([]agent.Staged{s})[0]
				require.False(t, res.IsError, res.Text)
				assert.Equal(t, u.judged, len(g.seen) == 1, "judged")
				assert.Equal(t, u.asked || u.judged && !allow, len(e.asked) == 1, "asked")
				assert.Equal(t, min(u.start, u.now).String(), e.audit.last().Mode)
			})
		}
	}
	for _, now := range []agent.Mode{safety, auto, skip} {
		for _, allow := range []bool{true, false} {
			t.Run(fmt.Sprintf("while-judging-%s-%t", now, allow), func(t *testing.T) {
				g := &gate{}
				e := modeEnv(t, auto, g)
				g.say = func([]tools.Proposal) (tools.Verdict, error) { return tools.Verdict{Allow: allow}, e.reg.SetMode(now) }
				require.False(t, e.call("scale", scaleEast).IsError)
				assert.Equal(t, !allow || now == safety, len(e.asked) == 1, "asked")
			})
		}
	}
}

// Every mode since the change was asked for counts, not only the first and the last.
func TestAModePassedThroughCounts(t *testing.T) {
	const safety, auto, skip = agent.ModeSafety, agent.ModeAuto, agent.ModeDanger
	for name, u := range map[string]struct {
		start agent.Mode
		via   []agent.Mode
		asked bool // with a gatekeeper that allows
		mode  agent.Mode
	}{
		"auto-safety-auto": {auto, []agent.Mode{safety, auto}, true, safety},
		"auto-skip-auto":   {auto, []agent.Mode{skip, auto}, false, auto},
		"skip-safety-skip": {skip, []agent.Mode{safety, skip}, true, safety},
		"skip-auto-skip":   {skip, []agent.Mode{auto, skip}, true, auto},
	} {
		for _, when := range []string{"dry-run", "decision"} {
			if when == "decision" && u.start != auto {
				continue // nobody is asked: there is no such time
			}
			t.Run(name+"-"+when, func(t *testing.T) {
				g := &gate{}
				e := modeEnv(t, u.start, g)
				flipped := false
				flip := func() {
					if flipped {
						return
					}
					flipped = true
					for _, m := range u.via {
						_ = e.reg.SetMode(m)
					}
				}
				g.say = func([]tools.Proposal) (tools.Verdict, error) {
					if when == "decision" {
						flip()
					}

					return tools.Verdict{Allow: true}, nil
				}
				if when == "dry-run" {
					e.cl["east"].OnRequest(func(r fakecluster.Request) {
						if strings.Contains(r.RawQuery, "dryRun") {
							flip()
						}
					})
				}
				require.False(t, e.call("scale", scaleEast).IsError)
				require.True(t, flipped)
				assert.Equal(t, u.asked, len(e.asked) == 1, "asked")
				assert.Equal(t, u.mode.String(), e.audit.last().Mode)
			})
		}
	}

	e := modeEnv(t, safety, saying(tools.Verdict{Allow: true}, nil))
	require.NoError(t, e.reg.SetMode(auto))
	require.False(t, e.call("scale", scaleEast).IsError)
	assert.Empty(t, e.asked, "a mode left before the change was asked for does not count")
}

// A call that is planned again after the ones before it was asked for with them.
func TestAHeldCallKeepsTheModesSinceItWasAskedFor(t *testing.T) {
	g := &gate{}
	e := modeEnv(t, agent.ModeAuto, g)
	judged := 0
	g.say = func([]tools.Proposal) (tools.Verdict, error) {
		judged++
		_ = e.reg.SetMode(agent.ModeSafety)
		_ = e.reg.SetMode(agent.ModeAuto)

		return tools.Verdict{Allow: true}, nil
	}
	rr := e.stageAll(e.reg,
		stepCall("1", "scale", on("east", map[string]any{"replicas": 3})),
		stepCall("2", "scale", on("east", map[string]any{"replicas": 4})),
	)
	for _, r := range rr {
		assert.False(t, r.IsError, r.Text)
	}
	assert.Equal(t, 1, judged)
	assert.Len(t, e.asked, 2, "both changes are asked about")
}

// The reason for an allow is not why the user is asked.
func TestAnAllowIsNotAReasonToAsk(t *testing.T) {
	g := &gate{}
	e := modeEnv(t, agent.ModeAuto, g)
	g.say = func([]tools.Proposal) (tools.Verdict, error) {
		return tools.Verdict{Allow: true, Reason: "they asked for it", Model: "light-1"}, e.reg.SetMode(agent.ModeSafety)
	}
	require.False(t, e.call("scale", scaleEast).IsError)
	require.Len(t, e.asked, 1)
	assert.Empty(t, e.asked[0].Reason)
	rec := e.audit.last()
	assert.Empty(t, rec.Reason)
	assert.Equal(t, "light-1", rec.Gatekeeper)
	assert.Equal(t, tools.ByUser, rec.DecidedBy)
	assert.Equal(t, "safety", rec.Mode)
}
