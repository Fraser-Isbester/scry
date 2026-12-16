// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The gatekeeper is told whether a value it may not see is one the user typed.
func TestTheGatekeeperKnowsWhetherAHiddenValueWasTyped(t *testing.T) {
	const at = "secret default/db: data.password"
	for name, c := range map[string]struct {
		said  []string
		typed bool
	}{
		"typed":                     {[]string{"hi", "set the db password to " + newValue}, true},
		"end-of-sentence":           {[]string{"set it to " + newValue + "."}, true},
		"quoted":                    {[]string{`password="` + newValue + `", please`}, true},
		"quoted-with-period-inside": {[]string{`set password to "` + newValue + `."`}, false},
		"as-base64":                 {[]string{"data.password is " + b64(newValue)}, true},
		"another-value":             {[]string{"set it to battery-staple3"}, false},
		"part-of-the-value":         {[]string{"set it to " + newValue + "2"}, false},
		"more-of-the-value":         {[]string{"set it to " + newValue + "!"}, false},
		"end-of-a-value":            {[]string{"set it to my-" + newValue}, false},
		"none-named":                {[]string{"generate a new password"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := saying(tools.Verdict{Allow: true}, nil)
			e := modeEnv(t, agent.ModeAuto, g, func(o *tools.Options) { o.Said = func() []string { return c.said } })
			o := opaque()
			o.Object["data"].(map[string]any)["user"] = b64("admin")
			e.cl["east"].Add(o)
			res := e.call("patch_resource", map[string]any{
				"cluster": "east", "resource": "secrets", "name": "db", "namespace": "default", "patch": `{"data":{"password":"` + b64(newValue) + `"}}`,
			})
			require.False(t, res.IsError, res.Text)
			require.Len(t, g.seen, 1)
			assert.Equal(t, []tools.HiddenValue{{Path: at, Typed: c.typed}}, g.seen[0][0].Hidden, "only what changes")
			raw, err := json.Marshal(g.seen)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), newValue)
			assert.NotContains(t, string(raw), b64(newValue))
		})
	}

	g := saying(tools.Verdict{Allow: true}, nil)
	e := modeEnv(t, agent.ModeAuto, g, func(o *tools.Options) { o.Said = func() []string { return []string{"use hunter2hunter2"} } })
	require.False(t, e.call("apply_manifest", map[string]any{"cluster": "east", "manifest": secretManifest}).IsError)
	assert.Equal(t, []tools.HiddenValue{{Path: "secret default/s: stringData.k", Typed: true}}, g.seen[0][0].Hidden)
	require.False(t, e.call("scale", scaleEast).IsError)
	assert.Empty(t, g.seen[1][0].Hidden)
	key := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"
	body, err := json.Marshal(map[string]any{"spec": map[string]any{"key": key}})
	require.NoError(t, err)
	require.False(t, e.call("patch_resource", on("east", map[string]any{"patch": string(body)})).IsError)
	assert.Equal(t, []tools.HiddenValue{{Path: "deployment default/api: spec.key"}}, g.seen[2][0].Hidden, "hidden in any object")
}
