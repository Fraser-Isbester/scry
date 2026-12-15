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

func TestCheckAsksForLittle(t *testing.T) {
	rp := newReplay(t, fixture("anthropic_text.sse"))
	c := cfgFor(t, config.AgentProviderAnthropic, rp.srv.URL)
	require.NoError(t, Check(context.Background(), c))

	require.Len(t, rp.requests(), 1)
	var body struct {
		Model     string           `json:"model"`
		MaxTokens int              `json:"max_tokens"`
		Tools     []map[string]any `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(rp.requests()[0].Body, &body))
	assert.Equal(t, c.Model, body.Model)
	assert.Equal(t, 16, body.MaxTokens)
	assert.Len(t, body.Tools, 1, "a model that cannot call tools is of no use here")
}

func TestCheckVertexGeminiUsesTheChatPath(t *testing.T) {
	withADC(t, fakeADC{token: "ya29.tok"}, nil)
	rp := newReplay(t, fixture("openai_text.sse"))
	require.NoError(t, Check(context.Background(), vertexCfg(t, config.AgentProviderOpenAI, "gemini-x", rp.srv.URL)))
	assert.Equal(t, "/endpoints/openapi/chat/completions", rp.requests()[0].Path)
	assert.Contains(t, string(rp.requests()[0].Body), `"google/gemini-x"`)
}

func TestCheckDoesNotRetry(t *testing.T) {
	rp := newReplay(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"You have no credits remaining.","type":"insufficient_quota","code":"credit_balance_exhausted"}}`))
	})
	err := Check(context.Background(), cfgFor(t, config.AgentProviderOpenAI, rp.srv.URL))
	var pe *agent.ProviderError
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, http.StatusTooManyRequests, pe.Status)
	assert.Len(t, rp.requests(), 1)
}

func TestKey(t *testing.T) {
	t.Setenv("BOSUN_TEST_KEY", "k")
	k, err := Key(context.Background(), &config.Agent{APIKeyEnv: "BOSUN_TEST_KEY"}) //nolint:gosec // G101: names a variable, holds no credential
	require.NoError(t, err)
	assert.Equal(t, "k", k)
}
