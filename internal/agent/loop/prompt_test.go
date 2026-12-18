// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop_test

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent/loop"
	"github.com/stretchr/testify/assert"
)

func TestSystemPromptTUIAwarenessAndNavigateRule(t *testing.T) {
	p := loop.SystemPrompt("")

	// Identity: built-in Bosun fleet agent in TUI or headless via bosun mcp.
	assert.Contains(t, p, "Bosun's built-in fleet agent")
	assert.Contains(t, p, "bosun mcp")

	// Mandatory navigate_view rule for UI show/open/view/filter requests.
	assert.Contains(t, p, "MUST call navigate_view")
	assert.Contains(t, p, `namespace: "all"`)
	assert.Contains(t, p, "show me all the pods")
	assert.Contains(t, p, "faults_only: true")
	assert.Contains(t, p, "status!=Running")
	assert.Contains(t, p, `navigate_view(view: "logs", resource: "deployment/<name>", namespace: "<ns>")`)
	assert.Contains(t, p, "legal workspace actions (capabilities)")
	assert.Contains(t, p, "only invoke UI actions that are legal for the current view")
	assert.Contains(t, p, "state the limitation clearly")

	// Concise Bosun TUI reference: keybindings, fleet command syntax, slash commands.
	for _, want := range []string{
		"Ctrl-X",
		"Ctrl-L",
		"Ctrl-W",
		"Ctrl-O",
		"Shift-Tab",
		"Shift-G",
		":pods",
		":ctx",
		"@cluster1,cluster2",
		"/model",
		"/mode",
		"/help",
	} {
		assert.Contains(t, p, want)
	}
}
