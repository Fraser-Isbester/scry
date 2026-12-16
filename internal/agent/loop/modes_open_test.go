// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/loop"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func anthropicText(text string) string {
	in, _ := json.Marshal(text)

	return strings.Replace(anthropicDone, `"text":"Done."`, fmt.Sprintf(`"text":%s`, in), 1)
}

// A whole job in auto mode: the gatekeeper is asked once, at the endpoint of
// the conversation, with the light model, and sees the user's words only.
func TestAutoModeEndToEnd(t *testing.T) {
	cms := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	for name, tc := range map[string]struct {
		answer    string
		light     func(context.Context) (string, error)
		wantModel string
		wantAsked int
	}{
		"allowed":         {`{"decision":"allow","reason":"asked for"}`, func(context.Context) (string, error) { return "tiny", nil }, "tiny", 0},
		"asks":            {`{"decision":"ask","reason":"which one?"}`, func(context.Context) (string, error) { return "tiny", nil }, "tiny", 1},
		"no-light-model":  {`{"decision":"allow","reason":"asked for"}`, func(context.Context) (string, error) { return "", nil }, "test-model", 0},
		"lookup-fails":    {`{"decision":"allow","reason":"asked for"}`, func(context.Context) (string, error) { return "", assert.AnError }, "test-model", 0},
		"nobody-to-look":  {`{"decision":"allow","reason":"asked for"}`, nil, "test-model", 0},
		"nonsense-answer": {`allow`, nil, "test-model", 1},
	} {
		t.Run(name, func(t *testing.T) {
			var cl []*fakecluster.Cluster
			for _, n := range []string{"east", "west"} {
				c := fakecluster.New(t, fakecluster.Options{Name: n})
				c.Add(fakecluster.NewObject("v1", "ConfigMap", "default", "doomed"))
				cl = append(cl, c)
			}
			f := fleet.New(fakecluster.Config(t, fakecluster.Kubeconfig(t, cl...), "east"), fleet.Options{DialTimeout: 5 * time.Second})
			t.Cleanup(f.Close)
			require.NoError(t, f.Dial(context.Background(), "east", "west"))

			del := `{"tool":"delete_resource","args":{"cluster":%q,"resource":"configmaps","name":"doomed","namespace":"default"}}`
			model := newModel(t,
				anthropicToolUse("list_resources", `{"cluster":"west","resource":"configmaps","namespace":"default"}`),
				anthropicToolUse("apply_changes", `{"changes":[`+fmt.Sprintf(del, "east")+","+fmt.Sprintf(del, "west")+`]}`),
				anthropicText(tc.answer),
				anthropicDone,
			)
			t.Setenv("ANTHROPIC_API_KEY", "key-not-to-be-seen")
			cfg := &config.Agent{ //nolint:gosec // the key is read from the environment, which the test sets.
				Provider: config.AgentProviderAnthropic, Model: "test-model", BaseURL: model.srv.URL,
				AuditLog: filepath.Join(t.TempDir(), "audit.log"), APIKeyEnv: "ANTHROPIC_API_KEY",
			}
			require.NoError(t, cfg.Validate())
			var asked []*agent.Approval
			conv, err := loop.Open(context.Background(), agent.Deps{
				Config: cfg, Fleet: currentFleet{f, "east"}, LightModel: tc.light,
				ReadOnly: func(string) bool { return false },
				Approver: agenttest.ApproverFunc(func(_ context.Context, a *agent.Approval) (agent.Decision, error) {
					asked = append(asked, a)
					return agent.ApproveOnce, nil
				}),
				Source: "panel",
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = conv.Close() })
			require.NoError(t, conv.SetMode(agent.ModeAuto))
			ended := make(chan agent.Event, 1)
			conv.Subscribe(func(ev agent.Event) {
				if ev.Kind == agent.EventTurnEnded {
					ended <- ev
				}
			})
			require.NoError(t, conv.Submit("delete the doomed configmaps everywhere"))
			select {
			case ev := <-ended:
				require.NoError(t, ev.Err)
			case <-time.After(20 * time.Second):
				t.Fatal("the turn did not end")
			}

			assert.Len(t, asked, tc.wantAsked)
			for _, c := range cl {
				_, ok := c.Get(cms, "default", "doomed")
				assert.False(t, ok, c.Name())
			}
			judged := model.request(t, 2)
			assert.Contains(t, judged, `"model":"`+tc.wantModel+`"`)
			assert.Contains(t, judged, "delete the doomed configmaps everywhere")
			assert.NotContains(t, judged, "toolu_1", "no history")
			assert.NotContains(t, judged, "AGE", "no tool results")
			raw, err := os.ReadFile(cfg.AuditLog)
			require.NoError(t, err)
			assert.Contains(t, string(raw), `"gatekeeper":"`+tc.wantModel+`"`)
			assert.Contains(t, string(raw), `"mode":"auto"`)
			assert.NotContains(t, string(raw), "key-not-to-be-seen")
			assert.NotContains(t, judged, "key-not-to-be-seen")
		})
	}
}

// A value that the gatekeeper may not see is compared with what was typed.
func TestTheGatekeeperLearnsThatASecretValueWasTyped(t *testing.T) {
	for said, typed := range map[string]string{"set the db password to battery-staple2": "true", "set the db password to battery-staple3": "false"} {
		c := fakecluster.New(t, fakecluster.Options{Name: "east"})
		c.Add(fakecluster.NewObject("v1", "Secret", "default", "db"))
		f := fleet.New(fakecluster.Config(t, fakecluster.Kubeconfig(t, c), "east"), fleet.Options{DialTimeout: 5 * time.Second})
		t.Cleanup(f.Close)
		require.NoError(t, f.Dial(context.Background(), "east"))
		model := newModel(t,
			anthropicToolUse("patch_resource", `{"cluster":"east","resource":"secrets","name":"db","namespace":"default","patch":"{\"stringData\":{\"password\":\"battery-staple2\"}}"}`),
			anthropicText(`{"decision":"allow","reason":"asked for"}`),
			anthropicDone,
		)
		t.Setenv("ANTHROPIC_API_KEY", "key-not-to-be-seen")
		cfg := &config.Agent{ //nolint:gosec // the key is read from the environment, which the test sets.
			Provider: config.AgentProviderAnthropic, Model: "test-model", BaseURL: model.srv.URL,
			AuditLog: filepath.Join(t.TempDir(), "audit.log"), APIKeyEnv: "ANTHROPIC_API_KEY",
		}
		require.NoError(t, cfg.Validate())
		conv, err := loop.Open(context.Background(), agent.Deps{
			Config: cfg, Fleet: currentFleet{f, "east"}, ReadOnly: func(string) bool { return false }, Approver: agenttest.Always(agent.Deny), Source: "panel",
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = conv.Close() })
		require.NoError(t, conv.SetMode(agent.ModeAuto))
		ended := make(chan struct{})
		conv.Subscribe(func(ev agent.Event) {
			if ev.Kind == agent.EventTurnEnded {
				close(ended)
			}
		})
		require.NoError(t, conv.Submit(said))
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
			t.Fatal("the turn did not end")
		}
		judged := model.request(t, 1)
		assert.Contains(t, judged, `\"typedByUser\":`+typed, said)
		assert.Equal(t, typed == "true", strings.Contains(judged, "battery-staple2"), "only in the user's own words")
	}
}
