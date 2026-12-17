// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var secretGVR = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

// Two values of one length, which redaction shows alike.
const (
	oldValue = "correct-horse-1"
	newValue = "battery-staple2"
)

func opaque() *unstructured.Unstructured {
	o := fakecluster.NewObject("v1", "Secret", "default", "db")
	_ = unstructured.SetNestedField(o.Object, b64(oldValue), "data", "password")

	return o
}

func (e *env) secretValue() string {
	o, _ := e.cl["east"].Get(secretGVR, "default", "db")
	v, _, _ := unstructured.NestedString(o.Object, "data", "password")
	raw, _ := base64.StdEncoding.DecodeString(v)

	return string(raw)
}

func TestASecretRotatedToTheSameLengthIsAChange(t *testing.T) {
	patch := func(body string) map[string]any {
		return map[string]any{"cluster": "east", "resource": "secrets", "name": "db", "namespace": "default", "patch": body}
	}
	for name, c := range map[string]struct {
		tool string
		args map[string]any
	}{
		"patch":                 {"patch_resource", patch(`{"data":{"password":"` + b64(newValue) + `"}}`)},
		"with-a-visible-change": {"patch_resource", patch(`{"metadata":{"labels":{"rotated":"yes"}},"data":{"password":"` + b64(newValue) + `"}}`)},
		"apply": {"apply_manifest", map[string]any{
			"cluster": "east", "manifest": "apiVersion: v1\nkind: Secret\nmetadata:\n  name: db\n  namespace: default\ndata:\n  password: " + b64(newValue) + "\n",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := saying(tools.Verdict{}, nil) // asks the user, so that both are shown the change
			e := modeEnv(t, agent.ModeAuto, g)
			e.cl["east"].Add(opaque())
			res := e.call(c.tool, c.args)
			require.False(t, res.IsError, res.Text)
			assert.Equal(t, newValue, e.secretValue(), "the key is rotated")
			require.Len(t, e.asked, 1)
			require.Len(t, g.seen, 1)
			assert.Contains(t, e.asked[0].Detail, "values of a Secret change, not shown: data.password")
			assert.Contains(t, g.seen[0][0].Detail, "values of a Secret change, not shown: data.password")

			audit, err := json.Marshal(e.audit.records())
			require.NoError(t, err)
			for where, text := range map[string]string{"dialog": e.asked[0].Detail, "gatekeeper": g.seen[0][0].Detail, "model": res.Text, "audit": string(audit)} {
				for _, v := range []string{oldValue, newValue, b64(oldValue), b64(newValue)} {
					assert.NotContains(t, text, v, where)
				}
			}
		})
	}
}

func TestWhatRedactionShowsAlikeIsStillAChange(t *testing.T) {
	pem := func(s string) string { return "-----BEGIN PRIVATE KEY-----\n" + s + "\n-----END PRIVATE KEY-----" }
	for name, vals := range map[string][2]string{
		"private-key": {pem("AAAA"), pem("BBBB")},
		"kubeconfig":  {"clusters: 1\nusers: a\nserver: x", "clusters: 1\nusers: b\nserver: x"},
		"credential":  {"client-key-data: AAAA", "client-key-data: BBBB"},
	} {
		t.Run(name, func(t *testing.T) {
			e := modeEnv(t, agent.ModeSafety, nil)
			cm := fakecluster.NewObject("v1", "ConfigMap", "default", "cfg")
			require.NoError(t, unstructured.SetNestedField(cm.Object, vals[0], "data", "k"))
			e.cl["east"].Add(cm)
			body, err := json.Marshal(map[string]any{"data": map[string]any{"k": vals[1]}})
			require.NoError(t, err)
			res := e.call("patch_resource", map[string]any{"cluster": "east", "resource": "configmaps", "name": "cfg", "namespace": "default", "patch": string(body)})
			require.False(t, res.IsError, res.Text)
			require.Len(t, e.asked, 1, res.Text)
			assert.Contains(t, e.asked[0].Detail, "values that are not shown change: data.k")
			now, _ := e.cl["east"].Get(cmGVR, "default", "cfg")
			got, _, _ := unstructured.NestedString(now.Object, "data", "k")
			assert.Equal(t, vals[1], got)
		})
	}
}

func TestTheSameSecretValueIsNoChange(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.cl["east"].Add(opaque())
	res := e.call("patch_resource", map[string]any{
		"cluster": "east", "resource": "secrets", "name": "db", "namespace": "default", "patch": `{"data":{"password":"` + b64(oldValue) + `"}}`,
	})
	assert.Contains(t, res.Text, "nothing to change")
	assert.Empty(t, e.asked)
}

// edit changes the deployment of east behind the agent's back.
func (e *env) edit(f func(o *unstructured.Unstructured)) {
	o, ok := e.cl["east"].Get(deployGVR, "default", "api")
	require.True(e.t, ok)
	f(o)
	e.cl["east"].Add(o)
}

func (e *env) progress() {
	e.edit(func(o *unstructured.Unstructured) {
		_ = unstructured.SetNestedField(o.Object, o.GetResourceVersion(), "status", "observedGeneration")
	})
}

func (e *env) edited() {
	e.edit(func(o *unstructured.Unstructured) {
		_ = unstructured.SetNestedField(o.Object, "theirs", "spec", "paused")
	})
}

func (e *env) replaced() {
	o, ok := e.cl["east"].Get(deployGVR, "default", "api")
	require.True(e.t, ok)
	e.cl["east"].Delete(deployGVR, "default", "api")
	o.SetUID("")
	e.cl["east"].Add(o)
}

// version is how often the deployment was written, to see if a call did.
func (e *env) version() string {
	o, _ := e.cl["east"].Get(deployGVR, "default", "api")

	return o.GetResourceVersion()
}

var deployWrites = map[string]struct {
	tool string
	args map[string]any
}{
	"merge":     {"patch_resource", on("east", map[string]any{"patch": `{"metadata":{"labels":{"a":"b"}}}`})},
	"strategic": {"patch_resource", on("east", map[string]any{"type": "strategic", "patch": `{"spec":{"replicas":3}}`})},
	"json":      {"patch_resource", on("east", map[string]any{"type": "json", "patch": `[{"op":"replace","path":"/spec/replicas","value":3}]`})},
	"label":     {"label_resource", on("east", map[string]any{"set": map[string]string{"a": "b"}})},
	"restart":   {"restart", on("east", map[string]any{"resource": "deployments"})},
	"apply": {"apply_manifest", map[string]any{
		"cluster": "east", "manifest": "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\n  namespace: default\nspec:\n  replicas: 3\n",
	}},
}

const changedSince = "changed since it was shown"

func TestAChangeIsMadeToWhatWasShown(t *testing.T) {
	for name, w := range deployWrites {
		for what, u := range map[string]struct {
			meanwhile func(*env)
			ok        bool
		}{
			"rollout-status": {(*env).progress, true},
			"edited":         {(*env).edited, false},
			"replaced":       {(*env).replaced, false},
		} {
			t.Run(name+"-"+what, func(t *testing.T) {
				e := modeEnv(t, agent.ModeSafety, nil)
				var before string
				e.answer = func(*agent.Approval) agent.Decision {
					u.meanwhile(e)
					before = e.version()

					return agent.ApproveOnce
				}
				res := e.call(w.tool, w.args)
				require.Len(t, e.asked, 1, "it is not asked about again by itself")
				assert.Equal(t, u.ok, !res.IsError, res.Text)
				assert.Equal(t, u.ok, before != e.version(), "made or not")
				if !u.ok {
					assert.Contains(t, res.Text, changedSince)
					assert.Equal(t, tools.OutcomeError, e.audit.last().Outcome)
				}
			})
		}
	}
}

// The object may change in the instant between the last look and the write too:
// the server is told which version is meant.
func TestTheServerHoldsAWriteToTheVersionLookedAt(t *testing.T) {
	for name, w := range deployWrites {
		t.Run(name, func(t *testing.T) {
			e := modeEnv(t, agent.ModeDanger, nil)
			var sent int
			var before string
			e.cl["east"].OnRequest(func(r fakecluster.Request) {
				if r.Method == "PATCH" && !strings.Contains(r.RawQuery, "dryRun") {
					sent++
					e.edited()
					before = e.version()
				}
			})
			res := e.call(w.tool, w.args)
			assert.True(t, res.IsError, res.Text)
			assert.Contains(t, res.Text, changedSince)
			assert.Equal(t, before, e.version())
			assert.Equal(t, 1, sent, "not retried")
		})
	}
}

func TestScaleHoldsToTheReplicasShown(t *testing.T) {
	for what, u := range map[string]struct {
		meanwhile func(*env)
		ok        bool
	}{
		"rollout-status": {(*env).progress, true},
		"replaced":       {(*env).replaced, false},
		"scaled": {func(e *env) {
			e.edit(func(o *unstructured.Unstructured) {
				_ = unstructured.SetNestedField(o.Object, int64(9), "spec", "replicas")
			})
		}, false},
	} {
		t.Run(what, func(t *testing.T) {
			e := modeEnv(t, agent.ModeSafety, nil)
			e.answer = func(*agent.Approval) agent.Decision { u.meanwhile(e); return agent.ApproveOnce }
			res := e.call("scale", scaleEast)
			assert.Equal(t, u.ok, !res.IsError, res.Text)
			assert.Equal(t, u.ok, e.liveReplicas("east") == 3)
			if !u.ok {
				assert.Contains(t, res.Text, changedSince)
			}
		})
	}
}

func TestDeleteHoldsToTheObjectShown(t *testing.T) {
	for _, when := range []string{"while-asking", "at-the-last-moment"} {
		t.Run(when, func(t *testing.T) {
			e := modeEnv(t, agent.ModeSafety, nil)
			deletes := 0
			if when == "while-asking" {
				e.answer = func(*agent.Approval) agent.Decision { e.replaced(); return agent.ApproveOnce }
			} else {
				e.cl["east"].OnRequest(func(r fakecluster.Request) {
					if r.Method == "DELETE" {
						deletes++
						if deletes == 2 { // the first is the dry run
							e.replaced()
						}
					}
				})
			}
			res := e.call("delete_resource", deleteEast)
			assert.True(t, res.IsError, res.Text)
			assert.Contains(t, res.Text, changedSince)
			assert.True(t, e.intact("east"), "another object of that name is left alone")
		})
	}
	e := modeEnv(t, agent.ModeSafety, nil)
	e.answer = func(*agent.Approval) agent.Decision { e.progress(); return agent.ApproveOnce }
	res := e.call("delete_resource", deleteEast)
	assert.False(t, res.IsError, res.Text)
}

func TestAManifestCreatesOnlyWhatWasShownAsNew(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.answer = func(*agent.Approval) agent.Decision {
		e.cl["east"].Add(fakecluster.NewObject("v1", "ConfigMap", "default", "made"))
		return agent.ApproveOnce
	}
	const doc = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: %\n  namespace: default\ndata:\n  k: v\n"
	res := e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": strings.ReplaceAll(doc, "%", "first") + "---\n" + strings.ReplaceAll(doc, "%", "made")})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, changedSince)
	_, ok := e.cl["east"].Get(cmGVR, "default", "first")
	assert.False(t, ok, "all are looked at before the first is applied")

	res = e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": strings.ReplaceAll(doc, "%", "twice") + "---\n" + strings.ReplaceAll(doc, "%", "twice")})
	assert.True(t, res.IsError)
	assert.Contains(t, res.Text, "twice in the manifest")
}

func TestAStatusPatchRejectsAStatusChangeWhileAsking(t *testing.T) {
	e := modeEnv(t, agent.ModeSafety, nil)
	e.edit(func(o *unstructured.Unstructured) {
		o.Object["status"] = map[string]any{"phase": "Pending"}
	})
	e.answer = func(*agent.Approval) agent.Decision {
		// Controller updates status while the approval dialog is open.
		e.edit(func(o *unstructured.Unstructured) {
			o.Object["status"] = map[string]any{"phase": "Failed"}
		})

		return agent.ApproveOnce
	}
	res := e.call("patch_resource", on("east", map[string]any{
		"type":  "json",
		"patch": `[{"op":"replace","path":"/status/phase","value":"Ready"}]`,
	}))
	assert.True(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, changedSince)
}
