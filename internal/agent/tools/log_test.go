// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/tools"
	"github.com/stretchr/testify/assert"
)

func TestAProvidersWordsAreNotLogged(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	e := modeEnv(t, agent.ModeAuto, saying(tools.Verdict{}, &agent.ProviderError{Status: 401, Type: "authentication_error", Message: "bad key sk-12345"}))
	e.call("scale", scaleEast)
	assert.NotContains(t, buf.String(), "sk-12345")
	assert.Contains(t, buf.String(), "401")
	assert.Contains(t, buf.String(), "authentication_error")
}
