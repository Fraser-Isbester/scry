// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listEnv lists from srv with the key "secret".
func listEnv(t *testing.T, h http.HandlerFunc) (e *Env, baseURL string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	e = fakeEnv(t, nil, "")
	e.Key = func(context.Context, *config.Agent) (string, error) { return "secret", nil }
	e.VertexPublishers = srv.URL + "/publishers"

	return e, srv.URL
}

func TestListAnthropic(t *testing.T) {
	e, u := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "1000", r.URL.Query().Get("limit"))
		assert.NotEmpty(t, r.Header.Get("anthropic-version"))
		assert.Equal(t, "secret", r.Header.Get("x-api-key"))
		if r.URL.Query().Get("after_id") == "" {
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-a-1","line":"opus"}],"has_more":true,"last_id":"claude-a-1"}`))
			return
		}
		assert.Equal(t, "claude-a-1", r.URL.Query().Get("after_id"))
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-b-1","line":null}],"has_more":false}`))
	})
	mm, err := e.List(context.Background(), &Candidate{Config: config.Agent{Provider: config.AgentProviderAnthropic, BaseURL: u}})
	require.NoError(t, err)
	assert.Equal(t, []Model{{ID: "claude-a-1", Line: "opus"}, {ID: "claude-b-1"}}, mm)
}

func TestListSendsTheConfiguredCredential(t *testing.T) {
	var h http.Header
	e, u := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
		h = r.Header.Clone()
		assert.Equal(t, "v1", r.URL.Query().Get("api-version"))
		_, _ = w.Write([]byte(`{"data":[{"id":"models/m"}]}`))
	})
	mm, err := e.List(context.Background(), &Candidate{Config: config.Agent{
		Provider: config.AgentProviderAnthropic, BaseURL: u, AuthHeader: "Authorization", AuthScheme: "Bearer",
		Headers: map[string]string{"X-Team": "ops"}, QueryParams: map[string]string{"api-version": "v1"},
	}})
	require.NoError(t, err)
	assert.Equal(t, []Model{{ID: "m"}}, mm)
	assert.Equal(t, "Bearer secret", h.Get("Authorization"))
	assert.Empty(t, h.Get("x-api-key"))
	assert.Equal(t, "ops", h.Get("X-Team"))
}

func TestListOpenAI(t *testing.T) {
	e, u := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[{"id":"models/gemini-3-pro"},{"id":"gpt-9"}]}`))
	})
	mm, err := e.List(context.Background(), &Candidate{Config: config.Agent{Provider: config.AgentProviderOpenAI, BaseURL: u + "/v1/"}})
	require.NoError(t, err)
	assert.Equal(t, []Model{{ID: "gemini-3-pro"}, {ID: "gpt-9"}}, mm)
}

func TestListVertex(t *testing.T) {
	for provider, publisher := range map[string]string{
		config.AgentProviderOpenAI:    "google",
		config.AgentProviderAnthropic: "anthropic",
	} {
		t.Run(publisher, func(t *testing.T) {
			e, _ := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/publishers/"+publisher+"/models", r.URL.Path)
				assert.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
				assert.Equal(t, "proj", r.Header.Get("X-Goog-User-Project"))
				if r.URL.Query().Get("pageToken") == "" {
					_, _ = w.Write([]byte(`{"publisherModels":[{"name":"publishers/x/models/a"}],"nextPageToken":"n"}`))
					return
				}
				_, _ = w.Write([]byte(`{"publisherModels":[{"name":"publishers/x/models/b"}]}`))
			})
			mm, err := e.List(context.Background(), &Candidate{Config: config.Agent{Provider: provider, Vertex: &config.AgentVertex{Project: "proj"}}})
			require.NoError(t, err)
			assert.Equal(t, []Model{{ID: "a"}, {ID: "b"}}, mm)
		})
	}
}

func TestListFails(t *testing.T) {
	status, body := http.StatusOK, `{"data":[]}`
	e, u := listEnv(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	c := &Candidate{Label: "OpenAI", Config: config.Agent{Provider: config.AgentProviderOpenAI, BaseURL: u}}
	_, err := e.List(context.Background(), c)
	require.ErrorIs(t, err, ErrNoModel)

	status, body = http.StatusUnauthorized, `{"error":{"message":"bad key secret given"}}`
	_, err = e.List(context.Background(), c)
	require.ErrorContains(t, err, "bad key")
	require.ErrorContains(t, err, "401")
	assert.NotContains(t, err.Error(), "secret")
}

func TestListKeepsTheKeyFromOtherHosts(t *testing.T) {
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
	}))
	t.Cleanup(other.Close)
	e, u := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	_, err := e.List(context.Background(), &Candidate{Config: config.Agent{Provider: config.AgentProviderAnthropic, BaseURL: u}})
	require.ErrorContains(t, err, "307")
	assert.Zero(t, asked.Load(), "the other host is never asked")
}

func TestListFollowsARedirectOfTheSameHost(t *testing.T) {
	e, u := listEnv(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/moved" {
			http.Redirect(w, r, "/moved", http.StatusTemporaryRedirect)
			return
		}
		assert.Equal(t, "secret", r.Header.Get("x-api-key"))
		_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
	})
	mm, err := e.List(context.Background(), &Candidate{Config: config.Agent{Provider: config.AgentProviderAnthropic, BaseURL: u}})
	require.NoError(t, err)
	assert.Equal(t, []Model{{ID: "m"}}, mm)
}
