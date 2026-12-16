// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const disabledAPI = "Agent Platform API has not been used in project p before or it is disabled. Enable it by visiting https://console.developers.google.com then retry."

// catalogEnv is a catalog over an endpoint that lists ids and refuses models
// with the errors of refuse.
type catalogEnv struct {
	*Catalog
	cand   Candidate
	lists  atomic.Int32
	mx     sync.Mutex
	checks []string
	now    time.Time
}

func newCatalogEnv(t *testing.T, ids string, refuse map[string]error) *catalogEnv {
	t.Helper()
	ce := &catalogEnv{now: time.Now()}
	e, u := listEnv(t, func(w http.ResponseWriter, _ *http.Request) {
		ce.lists.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"` + strings.Join(strings.Fields(ids), `"},{"id":"`) + `"}]}`))
	})
	e.Check = func(_ context.Context, cfg *config.Agent) error {
		ce.mx.Lock()
		defer ce.mx.Unlock()
		ce.checks = append(ce.checks, cfg.Model)
		return refuse[cfg.Model]
	}
	ce.Catalog = NewCatalog(e)
	ce.Catalog.now = func() time.Time { return ce.now }
	ce.cand = Candidate{ID: OpenAI, Label: "OpenAI", Config: config.Agent{Provider: config.AgentProviderOpenAI, BaseURL: u}}

	return ce
}

func notFound(id string) error {
	return &agent.ProviderError{Status: http.StatusNotFound, Type: "invalid_request_error", Message: "The model `" + id + "` does not exist or you do not have access to it."}
}

func TestPickKeepsASetModel(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6-sol", nil)
	ce.cand.Config.Model = "mine"
	ch, err := ce.Pick(context.Background(), &ce.cand, false)
	require.NoError(t, err)
	assert.Equal(t, Choice{Model: "mine"}, ch)
	assert.Zero(t, ce.lists.Load())
	assert.Empty(t, ce.checks)
}

func TestPickStepsDownWhenAModelIsRefused(t *testing.T) {
	uu := map[string]error{
		"not-found":       notFound("gpt-6.2-sol"),
		"forbidden-model": &agent.ProviderError{Status: http.StatusForbidden, Message: "Project p does not have access to model gpt-6.2-sol"},
	}
	for k, e := range uu {
		t.Run(k, func(t *testing.T) {
			ce := newCatalogEnv(t, "gpt-6.2-sol gpt-6.1-sol", map[string]error{"gpt-6.2-sol": e})
			ch, err := ce.Pick(context.Background(), &ce.cand, false)
			require.NoError(t, err)
			assert.Equal(t, Choice{Model: "gpt-6.1-sol", Refused: []string{"gpt-6.2-sol"}}, ch)

			l, err := ce.Models(context.Background(), &ce.cand, false)
			require.NoError(t, err)
			assert.Equal(t, Listing{Models: []string{"gpt-6.2-sol", "gpt-6.1-sol"}, Default: "gpt-6.1-sol"}, l)
		})
	}
}

func TestPickStopsWhenTheAccountIsTheProblem(t *testing.T) {
	uu := map[string]struct {
		err  error
		want string
	}{
		"no-credits":   {&agent.ProviderError{Status: 429, Type: "insufficient_quota", Message: "You have no credits remaining."}, "You have no credits remaining."},
		"disabled-api": {&agent.ProviderError{Status: 403, Message: disabledAPI}, "it is disabled"},
		"bad-key":      {&agent.ProviderError{Status: 401, Message: "invalid key"}, "invalid key"},
		"network":      {errors.New("request to host failed"), "request to host failed"},
	}
	for k, u := range uu {
		t.Run(k, func(t *testing.T) {
			ce := newCatalogEnv(t, "gpt-6.2-sol gpt-6.1-sol", map[string]error{"gpt-6.2-sol": u.err})
			_, err := ce.Pick(context.Background(), &ce.cand, false)
			require.ErrorContains(t, err, u.want)
			assert.Len(t, ce.checks, 1)
		})
	}
}

func TestPickGivesUpAfterThree(t *testing.T) {
	ids := "gpt-6.4-sol gpt-6.3-sol gpt-6.2-sol gpt-6.1-sol"
	refuse := map[string]error{}
	for _, id := range strings.Fields(ids) {
		refuse[id] = notFound(id)
	}
	ce := newCatalogEnv(t, ids, refuse)
	_, err := ce.Pick(context.Background(), &ce.cand, false)
	require.ErrorIs(t, err, ErrNoModel)
	for _, id := range []string{"gpt-6.4-sol", "gpt-6.3-sol", "gpt-6.2-sol"} {
		require.ErrorContains(t, err, id)
	}
	assert.Len(t, ce.checks, 3)
}

func TestPickIsSharedAndRemembered(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6-sol", nil)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ch, err := ce.Pick(context.Background(), &ce.cand, false)
			assert.NoError(t, err)
			assert.Equal(t, "gpt-6-sol", ch.Model)
		}()
	}
	wg.Wait()
	_, err := ce.Pick(context.Background(), &ce.cand, true)
	require.NoError(t, err)
	assert.EqualValues(t, 1, ce.lists.Load())
	assert.Len(t, ce.checks, 1, "a success is not asked for again, even on retry")
}

func TestPickRetriesAFailureLater(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6-sol", map[string]error{"gpt-6-sol": errors.New("down")})
	pick := func(retry bool) {
		_, err := ce.Pick(context.Background(), &ce.cand, retry)
		require.ErrorContains(t, err, "down")
	}
	pick(false)
	pick(false)
	assert.Len(t, ce.checks, 1)
	pick(true)
	assert.Len(t, ce.checks, 2)
	ce.now = ce.now.Add(31 * time.Second)
	pick(false)
	assert.Len(t, ce.checks, 3)
}

func TestPickOutlivesACanceledCaller(t *testing.T) {
	ce := newCatalogEnv(t, "gpt-6-sol", nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ce.Pick(ctx, &ce.cand, false)
	require.ErrorIs(t, err, context.Canceled)
	ch, err := ce.Pick(context.Background(), &ce.cand, false)
	require.NoError(t, err, "the lookup went on without its first caller")
	assert.Equal(t, "gpt-6-sol", ch.Model)
	assert.EqualValues(t, 1, ce.lists.Load())
}

func TestModelsOfAnUnknownFamily(t *testing.T) {
	ce := newCatalogEnv(t, "qwen-3 llama-3", nil)
	l, err := ce.Models(context.Background(), &ce.cand, false)
	require.NoError(t, err)
	assert.Equal(t, Listing{Models: []string{"llama-3", "qwen-3"}}, l)

	_, err = ce.Pick(context.Background(), &ce.cand, false)
	require.ErrorIs(t, err, ErrNoModel)
	assert.Empty(t, ce.checks)
}

func TestPickFollowsTheLineOfTheAPI(t *testing.T) {
	ce := newCatalogEnv(t, "", nil)
	e, u := listEnv(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-novel-6","line":"fable"},{"id":"claude-opus-5-5","line":"opus"}]}`))
	})
	e.Check = func(context.Context, *config.Agent) error { return nil }
	ce.Catalog = NewCatalog(e)
	ch, err := ce.Pick(context.Background(), &Candidate{Config: config.Agent{Provider: config.AgentProviderAnthropic, BaseURL: u}}, false)
	require.NoError(t, err)
	assert.Equal(t, "claude-opus-5-5", ch.Model)
}

func TestModelsListsUnknownOnesLast(t *testing.T) {
	ce := newCatalogEnv(t, "qwen-3 gpt-4o gpt-6-sol llama-4", map[string]error{"gpt-6-sol": notFound("gpt-6-sol")})
	l, err := ce.Models(context.Background(), &ce.cand, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-6-sol", "gpt-4o", "llama-4", "qwen-3"}, l.Models)

	_, err = ce.Pick(context.Background(), &ce.cand, false)
	require.ErrorIs(t, err, ErrNoModel)
	assert.Equal(t, []string{"gpt-6-sol"}, ce.checks, "a model bosun does not know is not tried by itself")
}

func TestPickShowsWhyEveryModelWasRefused(t *testing.T) {
	const why = "Permission 'aiplatform.endpoints.predict' denied on resource '//models/gpt-6-sol'"
	ce := newCatalogEnv(t, "gpt-6-sol", map[string]error{"gpt-6-sol": &agent.ProviderError{Status: http.StatusForbidden, Message: why}})
	_, err := ce.Pick(context.Background(), &ce.cand, false)
	require.ErrorContains(t, err, why)
}
