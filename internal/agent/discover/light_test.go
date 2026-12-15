// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRankLight(t *testing.T) {
	uu := map[string]struct {
		ids  string
		want string
	}{
		"claude":                     {"claude-opus-5-5 claude-haiku-4-5 claude-haiku-5-5 claude-sonnet-5-5 claude-fable-5", "claude-haiku-5-5 claude-haiku-4-5"},
		"smallest-of-the-generation": {"gpt-6.2-sol gpt-6.2-terra gpt-6.2-luna", "gpt-6.2-luna gpt-6.2-terra"},
		"generation-before-size":     {"gpt-5-nano gpt-6.2-luna", "gpt-6.2-luna gpt-5-nano"},
		"gemini":                     {"gemini-4-neon gemini-4-hydrogen gemini-3-flash gemini-3-flash-lite", "gemini-4-hydrogen gemini-3-flash-lite gemini-3-flash"},
		"stable-before-preview":      {"gemini-3-flash-preview gemini-3-flash", "gemini-3-flash gemini-3-flash-preview"},
		"no-light-tier":              {"claude-opus-5-5 claude-nova-6", ""},
		"unknown-family":             {"llama-4 qwen-3", ""},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			var mm []Model
			for _, id := range strings.Fields(u.ids) {
				mm = append(mm, Model{ID: id})
			}
			assert.Equal(t, u.want, strings.Join(RankLight(mm), " "))
		})
	}
	assert.Equal(t, []string{"claude-poem-6"}, RankLight([]Model{{ID: "claude-poem-6", Line: "haiku"}}), "the endpoint says the tier")
}

func TestLightPicksTheFirstThatAnswers(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6.2-sol gpt-6.2-luna gpt-6.2-terra", map[string]error{"gpt-6.2-luna": notFound("gpt-6.2-luna")})
	ce.cand.Config.Model = "gpt-6.2-sol"
	for range 2 {
		id, err := ce.Light(context.Background(), &ce.cand)
		require.NoError(t, err)
		assert.Equal(t, "gpt-6.2-terra", id)
	}
	assert.Equal(t, []string{"gpt-6.2-luna", "gpt-6.2-terra"}, ce.checks, "looked up once")
	assert.EqualValues(t, 1, ce.lists.Load())

	ch, err := ce.Pick(context.Background(), withoutModel(&ce.cand), false)
	require.NoError(t, err)
	assert.Equal(t, "gpt-6.2-sol", ch.Model, "the default is remembered apart")
}

func withoutModel(c *Candidate) *Candidate {
	cp := *c
	cp.Config.Model = ""

	return &cp
}

func TestLightFindsNone(t *testing.T) {
	uu := map[string]struct {
		ids    string
		refuse map[string]error
	}{
		"no-light-model": {"gpt-6.2-sol", nil},
		"unknown-family": {"llama-4", nil},
		"all-refused":    {"gpt-6-luna", map[string]error{"gpt-6-luna": notFound("gpt-6-luna")}},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			ce := newCatalogEnv(t, u.ids, u.refuse)
			_, err := ce.Light(context.Background(), &ce.cand)
			require.ErrorIs(t, err, ErrNoModel)
		})
	}
}

func TestLightStopsWhenTheAccountIsTheProblem(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6-luna gpt-6-terra", map[string]error{"gpt-6-luna": &agent.ProviderError{Status: http.StatusTooManyRequests, Message: "no credits"}})
	_, err := ce.Light(context.Background(), &ce.cand)
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrNoModel))
	assert.Equal(t, []string{"gpt-6-luna"}, ce.checks)
}
