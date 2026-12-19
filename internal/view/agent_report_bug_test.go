// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAgentReportBugSlashHelpAndCompletion(t *testing.T) {
	assert.Contains(t, agentSlashHelp(), "/report-bug [note]")
	assert.Contains(t, agentSlashUsage(), "/report-bug [note]")

	matches, completing := slashHints(agentSlashSpecs(), "/rep")
	require.Len(t, matches, 1)
	assert.Equal(t, "report-bug", matches[0].name)
	assert.True(t, completing)
	assert.Equal(t, "/report-bug ", matches[0].completion())
}

func TestAgentReportBugSlashDispatch(t *testing.T) {
	t.Run("no active conversation flashes error", func(t *testing.T) {
		var gotLevel model.FlashLevel
		var gotMsg string
		app := &App{}
		app.flashFn = func(l model.FlashLevel, msg string) {
			gotLevel, gotMsg = l, msg
		}

		handled := app.agentSlashCmd("/report-bug something broke")
		assert.True(t, handled)
		assert.Equal(t, model.FlashErr, gotLevel)
		assert.Contains(t, gotMsg, "no active conversation")
	})

	t.Run("active conversation submits redacted bug report prompt", func(t *testing.T) {
		var submitted string
		e := newPanelEnv(t, func(h *agentHost) {
			h.onPrompt = func(prompt string) {
				submitted = prompt
			}
		})

		app := &App{version: "v0.9.0"}
		app.agentPanel = e.p

		handled := app.agentSlashCmd("/report-bug pods view froze")
		assert.True(t, handled)
		require.NotEmpty(t, submitted)
		assert.Contains(t, submitted, "pods view froze")
		assert.Contains(t, submitted, "Bosun v0.9.0")
		assert.Contains(t, submitted, "STRICTLY REDACT ALL USER PRIVATE CONTEXT")
		assert.Contains(t, submitted, "report_bug")
	})
}

func TestAgentReportBugCompactUserTranscript(t *testing.T) {
	th := newAgentTheme(config.NewStyles())
	o := &renderOpts{width: 80}

	withNote := renderEntry(&agent.Entry{
		Kind: agent.EntryUser,
		Text: buildReportBugPrompt("pods view froze", "v0.9.0"),
	}, th, o)
	require.Len(t, withNote, 1)
	assert.Equal(t, "❯ /report-bug pods view froze", withNote[0].String())

	noNote := renderEntry(&agent.Entry{
		Kind: agent.EntryUser,
		Text: buildReportBugPrompt("", "v0.9.0"),
	}, th, o)
	require.Len(t, noNote, 1)
	assert.Equal(t, "❯ /report-bug", noNote[0].String())
}
