// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAFailedLookupDoesNotLogTheProvidersWords(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	l := newLightModel(&config.Agent{}, nil, func(context.Context) (string, error) {
		return "", fmt.Errorf("listing: %w", &agent.ProviderError{Status: 403, Type: "permission_error", Message: "key sk-12345 may not"})
	})
	_, err := l.provider(context.Background())
	require.NoError(t, err, "the conversation's own model does")
	assert.NotContains(t, buf.String(), "sk-12345")
	assert.Contains(t, buf.String(), "403")
}

func TestAFailedTurnDoesNotLogTheProvidersWords(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	c := New(&Options{
		Provider: agenttest.NewProvider(agenttest.Step{Err: &agent.ProviderError{Status: 401, Type: "authentication_error", Message: "bad key sk-12345"}}),
		Tools:    &agenttest.ToolSet{},
	})
	t.Cleanup(func() { _ = c.Close() })
	ended := make(chan error, 1)
	c.Subscribe(func(ev agent.Event) {
		if ev.Kind == agent.EventTurnEnded {
			ended <- ev.Err
		}
	})
	require.NoError(t, c.Submit("hi"))
	err := <-ended
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "sk-12345", "provider keys must not reach the user")
	for _, e := range c.Transcript() {
		assert.NotContains(t, e.Text, "sk-12345", "provider keys must not appear in notices")
	}
	assert.NotContains(t, buf.String(), "sk-12345")
	assert.Contains(t, buf.String(), "401")
}
