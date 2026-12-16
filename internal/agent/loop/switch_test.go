// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/agent/loop"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type switchAuto struct {
	trusted map[string]bool
	mode    agent.Mode
	writes  int
}

func (f *switchAuto) SetAutoApprove(ctx string, on bool) error {
	if f.trusted == nil {
		f.trusted = map[string]bool{}
	}
	if on {
		f.trusted[ctx] = true
	} else {
		delete(f.trusted, ctx)
	}

	return nil
}

func (f *switchAuto) AutoApproved() []string {
	var out []string
	for k := range f.trusted {
		out = append(out, k)
	}

	return out
}

func (f *switchAuto) SetMode(m agent.Mode) error { f.mode = m; return nil }
func (f *switchAuto) Mode() agent.Mode           { return f.mode }
func (f *switchAuto) Settle([]agent.Staged) []agent.ToolResult {
	return nil
}

type namedProvider struct {
	*agenttest.Provider
	name  string
	model string
}

func (p *namedProvider) Name() string  { return p.name }
func (p *namedProvider) Model() string { return p.model }

func TestSetModelIdleKeepsHistoryAndState(t *testing.T) {
	p1 := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.TextStep("from model A", 0, agent.StopEnd)),
		name:     config.AgentProviderAnthropic,
		model:    "model-a",
	}
	p2 := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.TextStep("from model B", 0, agent.StopEnd)),
		name:     config.AgentProviderOpenAI,
		model:    "model-b",
	}
	auto := &switchAuto{writes: 3}
	var switchedTo string
	c, r := newConv(t, p1, toolSet(nil), func(o *loop.Options) {
		o.Auto = auto
		o.Info = agent.Info{Provider: p1.name, Model: p1.model, Endpoint: "api.anthropic.com", WritesEnabled: true}
		o.NewProvider = func(cfg *config.Agent) (agent.Provider, error) {
			assert.Equal(t, "model-b", cfg.Model)
			return p2, nil
		}
		o.OnSwitch = func(cfg *config.Agent, prov agent.Provider, _ func(context.Context) (string, error)) {
			switchedTo = prov.Model()
		}
	})

	require.NoError(t, c.SetAutoApprove("prod", true))
	require.NoError(t, c.SetMode(agent.ModeAuto))
	require.NoError(t, c.Submit("first question"))
	r.waitEnd(t)

	err := c.SetModel(agent.ModelOptions{
		Config: &config.Agent{Provider: config.AgentProviderOpenAI, Model: "model-b", BaseURL: "https://api.openai.com/v1"},
	})
	require.NoError(t, err)
	assert.Equal(t, "model-b", switchedTo)
	info := c.Info()
	assert.Equal(t, config.AgentProviderOpenAI, info.Provider)
	assert.Equal(t, "model-b", info.Model)
	assert.Equal(t, "api.openai.com", info.Endpoint)
	assert.Equal(t, []string{"prod"}, info.AutoApproved)
	assert.Equal(t, agent.ModeAuto, info.Mode)
	assert.Equal(t, 3, auto.writes, "used-up budget is preserved")

	require.NoError(t, c.Submit("second question"))
	r.waitEnd(t)

	reqs := p2.Requests()
	require.Len(t, reqs, 1)
	require.Len(t, reqs[0].Messages, 3, "new model sees prior user+assistant history plus new user message")
	assert.Equal(t, "first question", reqs[0].Messages[0].Blocks[0].Text)
	assert.Equal(t, "from model A", reqs[0].Messages[1].Blocks[0].Text)
	assert.Equal(t, "second question", reqs[0].Messages[2].Blocks[0].Text)

	said, typed := c.Said()
	assert.Equal(t, []string{"first question", "second question"}, said)
	assert.True(t, typed)
}

func TestSetModelDuringTurnAppliesNextTurn(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})

	p1 := &namedProvider{
		Provider: agenttest.NewProvider(
			agenttest.ToolUseStep(agenttest.Call("c1", "slow", map[string]any{})),
			agenttest.TextStep("finished on old", 0, agent.StopEnd),
		),
		name:  config.AgentProviderAnthropic,
		model: "model-a",
	}
	p2 := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.TextStep("answered on new", 0, agent.StopEnd)),
		name:     config.AgentProviderOpenAI,
		model:    "model-b",
	}
	ts := toolSet(func(ctx context.Context, c agent.ToolCall) agent.ToolResult {
		close(started)
		<-release
		return agent.ToolResult{Text: "tool ok"}
	}, "slow")

	c, r := newConv(t, p1, ts, func(o *loop.Options) {
		o.Info = agent.Info{Provider: p1.name, Model: p1.model}
		o.NewProvider = func(cfg *config.Agent) (agent.Provider, error) {
			return p2, nil
		}
	})

	require.NoError(t, c.Submit("run slow tool"))
	<-started

	// Switch model while the turn is mid-flight.
	require.NoError(t, c.SetModel(agent.ModelOptions{
		Config: &config.Agent{Provider: config.AgentProviderOpenAI, Model: "model-b", BaseURL: "https://api.openai.com/v1"},
	}))
	assert.Equal(t, "model-a", c.Info().Model, "in-flight reply stays on old model")

	close(release)
	r.waitEnd(t)

	// Old provider handled both steps of the first turn.
	assert.Len(t, p1.Requests(), 2)
	assert.Equal(t, "model-b", c.Info().Model, "switch takes effect once the reply finishes")

	require.NoError(t, c.Submit("next message"))
	r.waitEnd(t)
	assert.Len(t, p2.Requests(), 1)
}

func TestSetModelFailureKeepsOldModel(t *testing.T) {
	p1 := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.TextStep("still old", 0, agent.StopEnd)),
		name:     config.AgentProviderAnthropic,
		model:    "model-a",
	}
	c, r := newConv(t, p1, toolSet(nil), func(o *loop.Options) {
		o.Info = agent.Info{Provider: p1.name, Model: p1.model}
		o.NewProvider = func(*config.Agent) (agent.Provider, error) {
			return nil, errors.New("bad endpoint")
		}
	})

	err := c.SetModel(agent.ModelOptions{
		Config: &config.Agent{Provider: config.AgentProviderOpenAI, Model: "broken"},
	})
	require.ErrorContains(t, err, "bad endpoint")
	assert.Equal(t, "model-a", c.Info().Model)

	require.NoError(t, c.Submit("ping"))
	r.waitEnd(t)
	assert.Len(t, p1.Requests(), 1)
}

func TestSetModelStripsProviderPrivateBlocks(t *testing.T) {
	p1 := &namedProvider{
		Provider: agenttest.NewProvider(
			agenttest.Step{
				Events: []agent.StreamEvent{{
					Kind: agent.StreamDone,
					Stop: agent.StopToolUse,
					Message: agent.Message{
						Role: agent.RoleAssistant,
						Blocks: []agent.Block{
							{Kind: agent.BlockOpaque, Provider: config.AgentProviderAnthropic, Raw: json.RawMessage(`{"type":"thinking","thinking":"secret","signature":"sig"}`)},
							{Kind: agent.BlockToolUse, Provider: config.AgentProviderOpenAI, Raw: json.RawMessage(`{"google":{"thought_signature":"gsig"}}`), Call: agent.ToolCall{ID: "c1", Name: "get", Args: json.RawMessage(`{}`)}},
						},
					},
				}},
			},
			agenttest.TextStep("done", 0, agent.StopEnd),
		),
		name:  config.AgentProviderAnthropic,
		model: "model-a",
	}
	p2 := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.TextStep("from b", 0, agent.StopEnd)),
		name:     config.AgentProviderOpenAI,
		model:    "model-b",
	}
	ts := toolSet(func(context.Context, agent.ToolCall) agent.ToolResult {
		return agent.ToolResult{Text: "ok"}
	}, "get")
	c, r := newConv(t, p1, ts, func(o *loop.Options) {
		o.Info = agent.Info{Provider: p1.name, Model: p1.model}
		o.NewProvider = func(*config.Agent) (agent.Provider, error) { return p2, nil }
	})

	require.NoError(t, c.Submit("start"))
	r.waitEnd(t)

	require.NoError(t, c.SetModel(agent.ModelOptions{
		Config: &config.Agent{Provider: config.AgentProviderOpenAI, Model: "model-b", BaseURL: "https://api.openai.com/v1"},
	}))
	require.NoError(t, c.Submit("continue"))
	r.waitEnd(t)

	reqs := p2.Requests()
	require.Len(t, reqs, 1)
	for _, m := range reqs[0].Messages {
		for _, b := range m.Blocks {
			assert.NotEqual(t, agent.BlockOpaque, b.Kind)
			assert.Nil(t, b.Raw)
			assert.Empty(t, b.Provider)
		}
	}
}

func TestContextOverflowNotice(t *testing.T) {
	p := &namedProvider{
		Provider: agenttest.NewProvider(agenttest.Step{
			Err: &agent.ProviderError{
				Status:  http.StatusBadRequest,
				Type:    "invalid_request_error",
				Message: "prompt is too long: 215000 tokens > 200000 maximum",
			},
		}),
		name:  config.AgentProviderAnthropic,
		model: "small-model",
	}
	c, r := newConv(t, p, toolSet(nil), func(o *loop.Options) {
		o.Info = agent.Info{Provider: p.name, Model: p.model}
	})

	require.NoError(t, c.Submit("hello"))
	end := r.waitEnd(t)
	assert.Equal(t, agent.StopError, end.Stop)
	assert.Equal(t, "small-model", c.Info().Model, "bosun never switches models on its own")

	notices := entries(c, agent.EntryNotice)
	require.NotEmpty(t, notices)
	last := notices[len(notices)-1]
	assert.Equal(t, agent.NoticeError, last.Level)
	assert.Contains(t, last.Text, "does not fit small-model")
	assert.Contains(t, last.Text, "/model")
	assert.Contains(t, last.Text, "/new")
}
