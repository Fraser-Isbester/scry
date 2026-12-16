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
