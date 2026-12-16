// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/agenttest"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSwitchModelKeepsActiveSessionAndIsolatesOthers(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.resolved = "gpt-5"
	z.app.SetAgentOpener(func(_ context.Context, d agent.Deps) (agent.Conversation, error) {
		z.opens++
		z.got = append(z.got, d.Config)
		return agenttest.NewConversation(&agent.Info{Provider: d.Config.Provider, Model: d.Config.Model}), nil
	})

	// Open session 1 on Claude.
	z.app.agentStart(&claude.Config, claude.Label)
	require.Len(t, z.app.agentSessions, 1)
	sess1 := z.app.agentSessions[0]
	conv1 := sess1.Conv.(*agenttest.Conversation)
	require.NoError(t, conv1.SetAutoApprove("prod", true))
	require.NoError(t, conv1.SetMode(agent.ModeAuto))
	conv1.Emit(&agent.Event{Kind: agent.EventEntryAdded, Entry: agent.Entry{Kind: agent.EntryUser, Text: "keep me"}})

	// Ensure the shared watch manager is active.
	wm := z.app.ensureWatchManager()
	require.NotNil(t, wm)

	// Spawn session 2 (becomes active).
	z.app.newAgentSession()
	require.Len(t, z.app.agentSessions, 2)
	sess2 := z.app.agentSessions[1]
	conv2 := sess2.Conv.(*agenttest.Conversation)

	// Switch model on active session 2 via /model <id>.
	assert.True(t, z.app.agentSlashCmd("/model claude-haiku-4-5"))
	assert.Equal(t, 2, z.opens, "switching in-place does not reopen conversations")
	assert.Same(t, conv2, sess2.Conv)
	assert.False(t, conv2.Closed())
	assert.Equal(t, "claude-haiku-4-5", conv2.Info().Model)

	// Session 1 and watch are completely untouched.
	assert.False(t, conv1.Closed())
	assert.Empty(t, conv1.SetModels())
	assert.Equal(t, []string{"prod"}, conv1.Info().AutoApproved)
	assert.Equal(t, agent.ModeAuto, conv1.Info().Mode)
	assert.Same(t, wm, z.app.agentWatch, "watches carry on untouched")

	// New session uses the newly chosen model as default.
	z.app.newAgentSession()
	require.Len(t, z.app.agentSessions, 3)
	assert.Equal(t, "claude-haiku-4-5", z.got[len(z.got)-1].Model)
}

func TestSwitchModelDuringReplyAndOpenApproval(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.app.agentStart(&claude.Config, claude.Label)
	sess := z.app.activeAgentSession()
	require.NotNil(t, sess)
	conv := sess.Conv.(*agenttest.Conversation)

	conv.SetBusy(true)
	ans := make(chan agent.Decision, 1)
	sess.Panel.setPendingApproval(&agent.Approval{Tool: "scale", Summary: "replicas 1 -> 2"}, "prod", ans)

	z.app.agentCmd(cmd.NewInterpreter("agent model claude-sonnet-4-6"))

	assert.False(t, conv.Closed())
	assert.NotNil(t, sess.Panel.pendingApproval, "open approval stays open")
	assert.Equal(t, "test-model", conv.Info().Model, "old model stays active until reply ends")
	fl := z.flashed()
	require.NotEmpty(t, fl)
	assert.Contains(t, fl[len(fl)-1], "(after this reply)")
	require.Len(t, conv.SetModels(), 1)
	assert.Equal(t, "claude-sonnet-4-6", conv.SetModels()[0].Config.Model)

	// Once the turn ends, the new model is active.
	conv.Emit(&agent.Event{Kind: agent.EventTurnEnded, Stop: agent.StopEnd})
	assert.Equal(t, "claude-sonnet-4-6", conv.Info().Model)
}

func TestSwitchModelFailureKeepsOldModel(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.app.agentStart(&claude.Config, claude.Label)
	sess := z.app.activeAgentSession()
	require.NotNil(t, sess)
	conv := sess.Conv.(*agenttest.Conversation)
	conv.SetModelErr = errors.New("provider init failed")

	z.app.agentCmd(cmd.NewInterpreter("agent model bad-model"))

	assert.Equal(t, "test-model", conv.Info().Model)
	assert.Equal(t, claude.Config.Model, z.app.agentCfg.Model, "default for new sessions stays on old model")
	fl := z.flashed()
	require.NotEmpty(t, fl)
	assert.Contains(t, fl[len(fl)-1], "provider init failed")
}

func TestSwitchProviderViaUseKeepsSession(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.resolved = "gpt-5"
	z.app.agentStart(&claude.Config, claude.Label)
	sess := z.app.activeAgentSession()
	conv := sess.Conv.(*agenttest.Conversation)

	assert.True(t, z.app.agentSlashCmd("/use openai"))
	z.pump.run(t)
	z.pump.run(t)

	assert.Equal(t, 1, z.opens, "/use switches in-place without reopening")
	assert.False(t, conv.Closed())
	assert.Equal(t, "gpt-5", conv.Info().Model)
	assert.Equal(t, config.AgentProviderOpenAI, conv.Info().Provider)
	assert.Equal(t, "gpt-5", z.app.agentCfg.Model)
}

func TestSwitchModelOnBrokenOpenRestoresPreviousDefault(t *testing.T) {
	z := newZeroEnv(t, claude)
	z.app.SetAgentOpener(func(_ context.Context, _ agent.Deps) (agent.Conversation, error) {
		return nil, errors.New("cannot start")
	})
	z.app.agentCfg = &config.Agent{Provider: config.AgentProviderAnthropic, Model: "old-default"}
	z.app.agentStart(&claude.Config, claude.Label)
	assert.Equal(t, "old-default", z.app.agentCfg.Model)
}
