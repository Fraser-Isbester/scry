// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func animationsOf(t *testing.T, cfg string) any {
	t.Helper()
	var doc map[string]map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(cfg), &doc))
	ui, _ := doc["bosun"]["ui"].(map[string]any)

	return ui["animations"]
}

func TestHarnessTurnsAnimationsOff(t *testing.T) {
	assert.Equal(t, false, animationsOf(t, withoutAnimations(defaultConfig)))

	withUI := withoutAnimations("bosun:\n  refreshRate: 1\n  ui:\n    skin: x\n")
	assert.Equal(t, false, animationsOf(t, withUI))
	assert.Contains(t, withUI, "skin: x", "the rest is kept")
	assert.Contains(t, withUI, "refreshRate: 1")

	// What a test sets is left alone, and what is not a configuration too.
	on := "bosun:\n  ui:\n    animations: true\n"
	assert.Equal(t, on, withoutAnimations(on))
	assert.Equal(t, ": : bad", withoutAnimations(": : bad"))
	assert.Equal(t, "other: 1\n", withoutAnimations("other: 1\n"))
}
