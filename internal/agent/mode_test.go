// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package agent_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/stretchr/testify/assert"
)

func TestModes(t *testing.T) {
	var m agent.Mode
	assert.Equal(t, agent.ModeSafety, m, "safety unless told otherwise")

	var seen []string
	for range 4 {
		seen = append(seen, m.String())
		m = m.Next()
	}
	assert.Equal(t, []string{"safety", "auto", "danger", "safety"}, seen)

	for _, want := range []agent.Mode{agent.ModeSafety, agent.ModeAuto, agent.ModeDanger} {
		got, ok := agent.ParseMode(" " + want.String() + " ")
		assert.True(t, ok)
		assert.Equal(t, want, got)
	}
	got, ok := agent.ParseMode("skip")
	assert.True(t, ok, "the old name of danger mode")
	assert.Equal(t, agent.ModeDanger, got)
	got, ok = agent.ParseMode("yolo")
	assert.False(t, ok)
	assert.Equal(t, agent.ModeSafety, got)
}
