// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	// What the Anthropic and OpenAI APIs listed on 2026-12-15.
	anthropicIDs = "claude-fable-5-2 claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5 claude-fable-5-1 claude-opus-5 claude-sonnet-5 " +
		"claude-fable-5 claude-opus-4-8 claude-opus-4-7 claude-sonnet-4-6 claude-opus-4-6 claude-opus-4-5-20251101 claude-haiku-4-5-20251001"
	openAIIDs = "gpt-4.1 gpt-4o gpt-5.5 gpt-5.5-2026-04-23 gpt-5.5-pro gpt-5.6-sol gpt-6-astra gpt-6-luna gpt-6-sol gpt-6.1-sol gpt-6.1-terra " +
		"gpt-6.2-astra gpt-6.2-sol gpt-6.2-sol-healthcare gpt-6.3-astra gpt-image-2.6-flare gpt-realtime-2.1 gpt-audio-1.5"
)

func first(ids []string) string {
	if len(ids) == 0 {
		return ""
	}

	return ids[0]
}

func TestRankFirst(t *testing.T) {
	uu := map[string]struct{ ids, want string }{
		"anthropic":               {anthropicIDs, "claude-opus-5-5"},
		"openai":                  {openAIIDs, "gpt-6.2-sol"},
		"gemini-4":                {"gemini-3.1-pro-preview gemini-3.8-flash gemini-4-carbon gemini-4-hydrogen gemini-4-neon gemini-4-carbon-cyber-permissive", "gemini-4-neon"},
		"light-ships-first":       {"claude-haiku-6 claude-opus-5-5", "claude-opus-5-5"},
		"unknown-tier-new-major":  {"gemini-5-krypton gemini-4-neon", "gemini-5-krypton"},
		"unknown-tier-same-major": {"gemini-4-krypton gemini-4-neon", "gemini-4-neon"},
		"only-top":                {"gpt-6.3-astra", "gpt-6.3-astra"},
		"dated-only":              {"claude-opus-4-5@20251101", "claude-opus-4-5@20251101"},
		"undated-over-dated":      {"gpt-5.5-2026-04-23 gpt-5.5", "gpt-5.5"},
		"preview-without-a-tier":  {"gpt-4.5-preview gpt-4.1", "gpt-4.5-preview"},
		"gemini-without-a-tier":   {"gemini-5-preview gemini-4-neon", "gemini-5-preview"},
		"stable-over-preview":     {"gpt-7-preview gpt-7", "gpt-7"},
		"no-shape":                {"llama-3 gpt-image-2 gpt-audio-1.5 gpt-5.3-codex gpt-6.2-sol-healthcare gpt-5-search-api", ""},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			assert.Equal(t, u.want, first(Rank(modelsOf(strings.Fields(u.ids)))))
		})
	}
}

func TestRankOrder(t *testing.T) {
	assert.Equal(t, []string{"claude-opus-5-5", "claude-fable-6"}, Rank(modelsOf([]string{"claude-fable-6", "claude-opus-5-5"})),
		"the dearest tier is not the default because it ships first")
	assert.Equal(t, []string{"gemini-4-neon", "gemini-3.1-pro-preview", "gemini-4-hydrogen", "gemini-3.5-flash-lite", "gemini-4-carbon"},
		Rank(modelsOf([]string{"gemini-3.5-flash-lite", "gemini-4-carbon", "gemini-4-hydrogen", "gemini-3.1-pro-preview", "gemini-4-neon"})))
}

func TestRankUsesTheLineOfTheAPI(t *testing.T) {
	assert.Equal(t, []string{"claude-opus-5-5", "claude-novel-6"},
		Rank([]Model{{ID: "claude-novel-6", Line: "fable"}, {ID: "claude-opus-5-5", Line: "opus"}}))
}

func modelsOf(ids []string) []Model {
	mm := make([]Model, 0, len(ids))
	for _, id := range ids {
		mm = append(mm, Model{ID: id})
	}

	return mm
}
