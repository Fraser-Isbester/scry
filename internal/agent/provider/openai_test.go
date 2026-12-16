// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openaiFor(t *testing.T, file string) (agent.Provider, *replay) {
	t.Helper()

	rp := newReplay(t, fixture(file))

	return newProvider(t, cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)), rp
}

func TestOpenAIText(t *testing.T) {
	p, rp := openaiFor(t, "openai_text.sse")
	evs, err := run(t, p, &simpleReq)
	require.NoError(t, err)

	assert.Equal(t, "Hello, world", texts(evs), "reasoning content is ignored")
	done := last(evs)
	assert.Equal(t, agent.StopEnd, done.Stop)
	assert.Equal(t, agent.Usage{InputTokens: 21, OutputTokens: 4}, done.Usage)
	assert.Equal(t, "Hello, world", done.Message.Blocks[0].Text)

	req := rp.requests()[0]
	assert.Equal(t, "/chat/completions", req.Path)
	assert.Empty(t, req.Header.Get("Authorization"), "no key configured")
}

func TestOpenAIAuthVariants(t *testing.T) {
	t.Setenv("MODEL_KEY", "k-2")

	rp := newReplay(t, fixture("openai_text.sse"))
	c := cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)
	c.APIKeyEnv = "MODEL_KEY"
	_, err := run(t, newProvider(t, c), &simpleReq)
	require.NoError(t, err)
	assert.Equal(t, "Bearer k-2", rp.requests()[0].Header.Get("Authorization"))

	rp = newReplay(t, fixture("openai_text.sse"))
	c = cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)
	c.APIKeyEnv, c.AuthHeader = "MODEL_KEY", "api-key"
	c.QueryParams = map[string]string{"api-version": "2024-02-01"}
	c.MaxTokensParam = "max_completion_tokens"
	_, err = run(t, newProvider(t, c), &simpleReq)
	require.NoError(t, err)

	r := rp.requests()[0]
	assert.Equal(t, "k-2", r.Header.Get("Api-Key"))
	assert.Empty(t, r.Header.Get("Authorization"))
	assert.Equal(t, "api-version=2024-02-01", r.Query)
	assert.Contains(t, string(r.Body), `"max_completion_tokens":100`)
	assert.NotContains(t, string(r.Body), `"max_tokens"`)
}

func TestOpenAIParallelToolCalls(t *testing.T) {
	p, _ := openaiFor(t, "openai_parallel.sse")
	evs, err := run(t, p, &simpleReq)
	require.NoError(t, err)

	require.Len(t, evs, 3)
	assert.Equal(t, agent.ToolCall{ID: "call_a", Name: "get_resource"}, evs[0].Call)
	assert.Equal(t, agent.ToolCall{ID: "call_b", Name: "list_clusters"}, evs[1].Call)
	done := evs[2]
	assert.Equal(t, agent.StopToolUse, done.Stop)
	require.Len(t, done.Message.Blocks, 2)
	assert.JSONEq(t, `{"cluster":"a","name":"x"}`, string(done.Message.Blocks[0].Call.Args))
	assert.JSONEq(t, `{}`, string(done.Message.Blocks[1].Call.Args))
}

func TestOpenAIMissingIndexAndStopFinish(t *testing.T) {
	p, _ := openaiFor(t, "openai_noindex.sse")
	evs, err := run(t, p, &simpleReq)
	require.NoError(t, err)

	done := last(evs)
	assert.Equal(t, agent.StopToolUse, done.Stop, "tool calls win over finish_reason stop")
	require.Len(t, done.Message.Blocks, 2)
	assert.Equal(t, "call_1", done.Message.Blocks[0].Call.ID)
	assert.Equal(t, "get_resource", done.Message.Blocks[1].Call.Name)
	assert.JSONEq(t, `{"cluster":"b"}`, string(done.Message.Blocks[1].Call.Args))
}

func TestOpenAILengthWithoutDone(t *testing.T) {
	p, _ := openaiFor(t, "openai_length.sse")
	evs, err := run(t, p, &simpleReq)
	require.NoError(t, err)
	assert.Equal(t, agent.StopMaxTokens, last(evs).Stop)
}

func TestOpenAIStreamCutBeforeFinish(t *testing.T) {
	rp := newReplay(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n"))
	})
	evs, err := run(t, newProvider(t, cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)), &simpleReq)
	require.ErrorIs(t, err, errEarlyEnd)
	assert.Equal(t, "x", texts(evs))
}

func TestOpenAIMidStreamError(t *testing.T) {
	rp := newReplay(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\ndata: {\"error\":{\"type\":\"server_error\",\"message\":\"gone\"}}\n\n"))
	})
	_, err := run(t, newProvider(t, cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)), &simpleReq)

	var pe *agent.ProviderError
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, "gone", pe.Message)
}

func TestOpenAIRequestBody(t *testing.T) {
	rp := newReplay(t, fixture("openai_text.sse"))
	p := newProvider(t, cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL))
	req := agent.Request{
		System:    "be brief",
		MaxTokens: 512,
		Tools: []agent.ToolSpec{
			{Name: "list_clusters", Description: "List clusters", InputSchema: json.RawMessage(`{"type":"object"}`)},
		},
		Messages: []agent.Message{
			{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: "scale it"}}},
			{Role: agent.RoleAssistant, Blocks: []agent.Block{
				{Kind: agent.BlockToolUse, Call: agent.ToolCall{ID: "t1", Name: "list_clusters", Args: json.RawMessage(`{}`)}},
				{Kind: agent.BlockToolUse, Call: agent.ToolCall{ID: "t2", Name: "list_clusters", Args: json.RawMessage(`{"x`)}},
			}},
			{Role: agent.RoleUser, Blocks: []agent.Block{
				{Kind: agent.BlockText, Text: "extra"},
				{Kind: agent.BlockToolResult, Result: agent.ToolResult{CallID: "t1", Text: "one"}},
				{Kind: agent.BlockToolResult, Result: agent.ToolResult{CallID: "t2", Text: "", IsError: true}},
			}},
			{Role: agent.RoleAssistant, Blocks: []agent.Block{{Kind: agent.BlockText, Text: "done"}}},
		},
	}
	_, err := run(t, p, &req)
	require.NoError(t, err)

	const want = `{
	  "model": "test-model",
	  "max_tokens": 512,
	  "stream": true,
	  "tool_choice": "auto",
	  "tools": [{"type": "function", "function": {"name": "list_clusters", "description": "List clusters", "parameters": {"type":"object"}}}],
	  "messages": [
	    {"role": "system", "content": "be brief"},
	    {"role": "user", "content": "scale it"},
	    {"role": "assistant", "content": null, "tool_calls": [
	      {"id": "t1", "type": "function", "function": {"name": "list_clusters", "arguments": "{}"}},
	      {"id": "t2", "type": "function", "function": {"name": "list_clusters", "arguments": "{}"}}
	    ]},
	    {"role": "tool", "tool_call_id": "t1", "content": "one"},
	    {"role": "tool", "tool_call_id": "t2", "content": "(no output)"},
	    {"role": "user", "content": "extra"},
	    {"role": "assistant", "content": "done"}
	  ]
	}`
	assert.JSONEq(t, want, string(rp.requests()[0].Body))
}

func TestOpenAINoToolsNoToolChoice(t *testing.T) {
	rp := newReplay(t, fixture("openai_text.sse"))
	_, err := run(t, newProvider(t, cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL)), &simpleReq)
	require.NoError(t, err)
	assert.NotContains(t, string(rp.requests()[0].Body), "tool_choice")
	assert.NotContains(t, string(rp.requests()[0].Body), "stream_options")
}

// Gemini refuses the next step of a turn without the signature it gave a call.
func TestOpenAICallsKeepWhatTheProviderAttached(t *testing.T) {
	const sig = `{"google":{"thought_signature":"c2ln"}}`
	for name, chunks := range map[string][]string{
		"with the call": {`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","extra_content":` + sig + `,"function":{"name":"get","arguments":"{}"}},{"index":1,"id":"b","type":"function","function":{"name":"get","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`},
		"later": {
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"get","arguments":"{}"}},{"index":1,"id":"b","type":"function","function":{"name":"get","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"extra_content":` + sig + `,"function":{"arguments":""}}]},"finish_reason":"tool_calls"}]}`,
		},
		"then null": {
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","extra_content":` + sig + `,"function":{"name":"get","arguments":""}},{"index":1,"id":"b","type":"function","extra_content":null,"function":{"name":"get","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"extra_content":null,"function":{"arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rp := newReplay(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, c := range chunks {
					_, _ = w.Write([]byte("data: " + c + "\n\n"))
				}
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			})
			p, err := New(cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL), nil)
			require.NoError(t, err)
			ask := agent.Message{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: "hi"}}}
			var said agent.Message
			for range 2 {
				req := agent.Request{Messages: []agent.Message{ask}}
				if len(said.Blocks) > 0 {
					req.Messages = append(req.Messages, said)
				}
				s, err := p.Stream(context.Background(), req)
				require.NoError(t, err)
				for {
					ev, err := s.Recv()
					require.NoError(t, err)
					if ev.Kind == agent.StreamDone {
						said = ev.Message
						break
					}
				}
				require.NoError(t, s.Close())
			}
			var body struct {
				Messages []struct {
					ToolCalls []map[string]json.RawMessage `json:"tool_calls"`
				} `json:"messages"`
			}
			require.NoError(t, json.Unmarshal(rp.requests()[1].Body, &body))
			calls := body.Messages[len(body.Messages)-1].ToolCalls
			require.Len(t, calls, 2)
			require.Contains(t, calls[0], "extra_content")
			assert.JSONEq(t, sig, string(calls[0]["extra_content"]))
			assert.NotContains(t, calls[1], "extra_content")
		})
	}
}

func TestOpenAIGeminiSkipThoughtSignature(t *testing.T) {
	hist := []agent.Message{
		{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: "check pods"}}},
		{Role: agent.RoleAssistant, Blocks: []agent.Block{
			{Kind: agent.BlockToolUse, Call: agent.ToolCall{ID: "c1", Name: "get", Args: json.RawMessage(`{}`)}},
			{Kind: agent.BlockToolUse, Call: agent.ToolCall{ID: "c2", Name: "list", Args: json.RawMessage(`{}`)}},
		}},
		{Role: agent.RoleUser, Blocks: []agent.Block{
			{Kind: agent.BlockToolResult, Result: agent.ToolResult{CallID: "c1", Text: "ok"}},
			{Kind: agent.BlockToolResult, Result: agent.ToolResult{CallID: "c2", Text: "ok"}},
		}},
	}

	t.Run("gemini injects skip validator on unsigned history tool calls", func(t *testing.T) {
		cfg := cfgFor(t, config.AgentProviderOpenAI, "https://generativelanguage.googleapis.com/v1beta/openai")
		cfg.Model = "gemini-3-pro"
		p, err := New(cfg, nil)
		require.NoError(t, err)

		raw, err := p.(*openai).body(&agent.Request{Messages: hist})
		require.NoError(t, err)
		var body struct {
			Messages []struct {
				Role      string                       `json:"role"`
				ToolCalls []map[string]json.RawMessage `json:"tool_calls"`
			} `json:"messages"`
		}
		require.NoError(t, json.Unmarshal(raw, &body))
		require.Len(t, body.Messages[1].ToolCalls, 2)
		assert.JSONEq(t, `{"google":{"thought_signature":"skip_thought_signature_validator"}}`, string(body.Messages[1].ToolCalls[0]["extra_content"]))
		assert.NotContains(t, body.Messages[1].ToolCalls[1], "extra_content")
	})

	t.Run("non-gemini openai does not inject extra_content", func(t *testing.T) {
		cfg := cfgFor(t, config.AgentProviderOpenAI, "https://api.openai.com/v1")
		cfg.Model = "gpt-5"
		p, err := New(cfg, nil)
		require.NoError(t, err)

		raw, err := p.(*openai).body(&agent.Request{Messages: hist})
		require.NoError(t, err)
		assert.NotContains(t, string(raw), "extra_content")
		assert.NotContains(t, string(raw), "skip_thought_signature_validator")
	})
}
