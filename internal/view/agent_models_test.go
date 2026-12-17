// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/discover"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/fraser-isbester/bosun/internal/ui/dialog"
	"github.com/fraser-isbester/bosun/internal/view/cmd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listing makes the catalog of an app answer from a table, by label.
func (z *zeroEnv) listing(models map[string][]string, def map[string]string) {
	z.app.agentModels = func(ctx context.Context, c *discover.Candidate) (discover.Listing, error) {
		if c.Label == "slow" {
			<-ctx.Done()
			return discover.Listing{}, ctx.Err()
		}
		mm, ok := models[c.Label]
		if !ok {
			return discover.Listing{}, errors.New("the endpoint answered 401")
		}
		return discover.Listing{Models: mm, Default: def[c.Label]}, nil
	}
}

// entries are the lines of the open selection dialog.
func (z *zeroEnv) entries() []string {
	z.t.Helper()
	l, ok := z.app.GetFocus().(*tview.List)
	require.True(z.t, ok, "the list has the keyboard")
	out := make([]string, 0, l.GetItemCount())
	for i := range l.GetItemCount() {
		s, _ := l.GetItemText(i)
		out = append(out, s)
	}

	return out
}

func (z *zeroEnv) press(kk ...tcell.Key) {
	for _, k := range kk {
		z.app.GetFocus().InputHandler()(tcell.NewEventKey(k, 0, tcell.ModNone), func(p tview.Primitive) { z.app.SetFocus(p) })
	}
}

func TestModelPickerListsEveryProvider(t *testing.T) {
	for _, how := range []string{"slash", "command"} {
		t.Run(how, func(t *testing.T) {
			z := newZeroEnv(t, claude, gpt)
			z.listing(map[string][]string{discover.OpenAI: {"gpt-b", "gpt-a"}}, map[string]string{discover.OpenAI: "gpt-a"})
			if how == "slash" {
				assert.True(t, z.app.agentSlashCmd("/model"))
			} else {
				z.app.agentCmd(cmd.NewInterpreter("agent model"))
			}
			z.pump.run(t)
			assert.Equal(t, []string{
				"anthropic · unavailable: the endpoint answered 401",
				"openai · gpt-b",
				"openai · gpt-a (default)",
			}, z.entries())

			z.press(tcell.KeyDown, tcell.KeyEnter)
			require.Len(t, z.got, 1)
			assert.Equal(t, "gpt-b", z.got[0].Model)
			assert.Equal(t, "OPENAI_API_KEY", z.got[0].APIKeyEnv)
		})
	}
}

func TestModelPickerUnavailableStartsNothing(t *testing.T) {
	z := newZeroEnv(t, gpt)
	z.listing(nil, nil)
	z.app.agentSlashCmd("/model")
	z.pump.run(t)
	z.press(tcell.KeyEnter)
	assert.Zero(t, z.opens)
	assert.Contains(t, z.flashed()[len(z.flashed())-1], "401")
}

func TestModelPickerDoesNotWaitForASlowProvider(t *testing.T) {
	old := agentListWait
	agentListWait = 20 * time.Millisecond
	t.Cleanup(func() { agentListWait = old })
	slow := cand(discover.Gemini, &config.Agent{Provider: config.AgentProviderOpenAI, BaseURL: "https://slow.example.com"})
	slow.Label = "slow"
	z := newZeroEnv(t, slow, gpt)
	z.listing(map[string][]string{discover.OpenAI: {"gpt-a"}}, nil)
	z.app.agentSlashCmd("/model")
	z.pump.run(t)
	assert.Equal(t, []string{"slow · unavailable: no answer yet", "openai · gpt-a"}, z.entries())
}

func TestModelPickerListsTheConfiguredEndpointOnce(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.app.Config.Bosun.Agent = &config.Agent{Provider: config.AgentProviderOpenAI, Model: "mine", APIKeyEnv: "OPENAI_API_KEY", SystemPrompt: "kept"} //nolint:gosec // G101: names a variable, holds no credential
	z.listing(map[string][]string{"api.openai.com": {"gpt-a"}, discover.Anthropic: {"claude-a"}}, nil)
	z.app.agentSlashCmd("/model")
	z.pump.run(t)
	assert.Equal(t, []string{"api.openai.com · mine (default)", "api.openai.com · gpt-a", "anthropic · claude-opus-5-5 (default)", "anthropic · claude-a"}, z.entries(),
		"a model that was set is the default, listed or not")

	z.press(tcell.KeyDown, tcell.KeyEnter)
	require.Len(t, z.got, 1)
	assert.Equal(t, "gpt-a", z.got[0].Model)
	assert.Equal(t, "kept", z.got[0].SystemPrompt)
	assert.Equal(t, "mine", z.app.Config.Bosun.Agent.Model, "config.yaml's section is not touched")
}

func TestModelPickerEscKeepsTheConversation(t *testing.T) {
	z := newZeroEnv(t, claude)
	z.listing(map[string][]string{discover.Anthropic: {"claude-a"}}, nil)
	z.ctrlX()
	z.pump.run(t)
	z.pump.run(t)
	before := z.app.GetFocus()
	z.app.agentSlashCmd("/model")
	z.pump.run(t)
	z.press(tcell.KeyEscape)
	assert.False(t, dialogShown(z.app))
	assert.Same(t, z.conv, z.app.agentPanel.Conversation())
	assert.Equal(t, 1, z.opens)
	assert.Equal(t, before, z.app.GetFocus())
}

func TestModelPickerLeavesAnOpenDialogAlone(t *testing.T) {
	z := newZeroEnv(t, gpt)
	z.listing(map[string][]string{discover.OpenAI: {"gpt-a"}}, nil)
	z.app.agentSlashCmd("/model")
	d := z.app.Styles.Dialog()
	dialog.ShowSelection(&d, z.app.Main, "approval", []string{"deny"}, func(int) {})
	open := z.app.Main.GetPrimitive(dialogPage)
	z.pump.run(t)
	assert.Same(t, open, z.app.Main.GetPrimitive(dialogPage))
	assert.Contains(t, z.flashed()[len(z.flashed())-1], "/model")
}

func TestModelPickerWithoutCredentials(t *testing.T) {
	z := newZeroEnv(t)
	z.app.agentSlashCmd("/model")
	z.pump.run(t)
	assert.False(t, dialogShown(z.app))
	assert.Contains(t, z.flashed()[len(z.flashed())-1], agentNoCredentials)
}

func TestModelForcedLooksNothingUp(t *testing.T) {
	z := newZeroEnv(t, claude)
	z.ctrlX()
	z.pump.run(t)
	z.pump.run(t)
	z.app.agentModels = func(context.Context, *discover.Candidate) (discover.Listing, error) {
		t.Error("looked up")
		return discover.Listing{}, nil
	}
	z.app.agentSlashCmd("/model some-id")
	assert.Equal(t, 1, z.opens, "switching in-place does not reopen")
	assert.Equal(t, "some-id", z.app.agentCfg.Model)
	assert.Equal(t, "some-id", z.app.agentPanel.Conversation().Info().Model)
	assert.Equal(t, 1, z.finds)
}

func TestPickSaysWhatWasRefused(t *testing.T) {
	z := newZeroEnv(t, gpt)
	z.refused = []string{"a"}
	z.ctrlX()
	z.pump.run(t)
	z.pump.run(t)
	assert.Equal(t, "agent: openai · picked (no access to a)", z.flashed()[len(z.flashed())-1])
	assert.Equal(t, []bool{false}, z.retries, "opening the panel does not force a retry")

	z.app.agentCmd(cmd.NewInterpreter("agent use openai"))
	z.pump.run(t)
	z.pump.run(t)
	assert.Equal(t, []bool{false, true}, z.retries)
}

func TestSelectionFitsTheScreen(t *testing.T) {
	l := tview.NewList().ShowSecondaryText(false)
	for range 60 {
		l.AddItem("a model", "", 0, nil)
	}
	m := ui.NewModalList("<t>", l)
	s := tcell.NewSimulationScreen("UTF-8")
	require.NoError(t, s.Init())
	s.SetSize(80, 24)
	m.Draw(s)
	_, y, _, h := m.GetRect()
	assert.GreaterOrEqual(t, y, 0)
	assert.LessOrEqual(t, y+h, 24)
}

func TestModelPickerLeavesAnApprovalAlone(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(fmt.Sprintf("inline=%t", inline), func(t *testing.T) {
			z := newZeroEnv(t, claude)
			z.listing(map[string][]string{discover.Anthropic: {"claude-a"}}, nil)
			z.ctrlX()
			z.pump.run(t)
			z.pump.run(t)
			z.app.agentSlashCmd("/model")
			ap := &agent.Approval{Action: agent.Action{Verb: "delete", Object: "pod/a", Cluster: "c"}}
			if inline {
				z.app.agentPanel.setPendingApproval(ap, "c", make(chan agent.Decision, 1))
			} else {
				d := z.app.Styles.Dialog()
				dialog.ShowApproval(&d, z.app.Main, &dialog.ApprovalSpec{Verb: "delete", Object: "pod/a"}, func(dialog.ApprovalChoice) {})
			}
			z.pump.run(t)
			assert.False(t, dialogShown(z.app))
			assert.Contains(t, z.flashed()[len(z.flashed())-1], "/model")

			z.app.agentCmd(cmd.NewInterpreter("agent use"))
			z.pump.run(t)
			assert.False(t, dialogShown(z.app), "nor does the list of :agent use")
		})
	}
}

func TestChosenModelWinsOverALatePick(t *testing.T) {
	for name, pickErr := range map[string]error{"picked": nil, "failed": errors.New("down")} {
		t.Run(name, func(t *testing.T) {
			z := newZeroEnv(t, gpt)
			release := make(chan struct{})
			z.app.agentResolve = func(context.Context, *discover.Candidate, bool) (discover.Choice, error) {
				<-release
				return discover.Choice{Model: "auto"}, pickErr
			}
			z.listing(map[string][]string{discover.OpenAI: {"gpt-b"}}, nil)
			z.ctrlX()
			z.pump.run(t) // found; the pick hangs
			z.app.agentSlashCmd("/model")
			z.pump.run(t)
			z.press(tcell.KeyEnter)
			require.Len(t, z.got, 1)

			close(release)
			z.pump.run(t)
			require.Len(t, z.got, 1, "the late pick is dropped")
			assert.Equal(t, "gpt-b", z.app.agentCfg.Model)
			assert.Nil(t, z.app.agentFailed)
		})
	}
}

func TestAnotherProviderKeepsTheConfiguredLimits(t *testing.T) {
	for _, how := range []string{"/model", "/use anthropic"} {
		t.Run(how, func(t *testing.T) {
			z := newZeroEnv(t, claude)
			no := false
			z.app.Config.Bosun.Agent = &config.Agent{ //nolint:gosec // G101: names a variable, holds no credential
				Provider: config.AgentProviderOpenAI, Model: "mine", APIKeyEnv: "OPENAI_API_KEY", BaseURL: "https://llm.example.com/v1",
				Headers: map[string]string{"X-Team": "ops"}, MaxTokensParam: "max_completion_tokens",
				Writes: &no, SystemPrompt: "kept", AuditLog: "/tmp/audit.log", MaxSteps: 7,
			}
			z.listing(map[string][]string{discover.Anthropic: {"claude-a"}}, nil)
			z.app.agentSlashCmd(how)
			z.pump.run(t)
			if how == "/model" {
				z.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
			} else {
				z.pump.run(t)
			}
			got := z.app.agentCfg
			require.NotNil(t, got)
			assert.Equal(t, config.AgentProviderAnthropic, got.Provider)
			assert.Equal(t, "ANTHROPIC_API_KEY", got.APIKeyEnv)
			assert.Equal(t, "https://api.anthropic.com", got.BaseURL)
			assert.Empty(t, got.Headers, "headers belong to the endpoint they were set for")
			assert.Empty(t, got.MaxTokensParam)
			require.NotNil(t, got.Writes)
			assert.False(t, *got.Writes)
			assert.Equal(t, "kept", got.SystemPrompt)
			assert.Equal(t, "/tmp/audit.log", got.AuditLog)
			assert.Equal(t, 7, got.MaxSteps)
		})
	}
}

func TestChosenModelWinsOverALateSearch(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.app.agentCmd(cmd.NewInterpreter("agent use anthropic"))
	z.pump.run(t)
	z.pump.run(t)
	require.Len(t, z.got, 1)

	z.app.agentSlashCmd("/use openai")
	z.app.agentSlashCmd("/model mine")
	assert.Equal(t, "mine", z.app.agentCfg.Model)
	z.pump.run(t) // found, too late
	select {
	case f := <-z.pump.ch:
		f()
	case <-time.After(50 * time.Millisecond):
	}
	assert.Equal(t, "mine", z.app.agentCfg.Model, "the late search starts nothing")
	assert.Equal(t, "mine", z.app.agentPanel.Conversation().Info().Model)

	z.app.agentSlashCmd("/use openai")
	z.pump.run(t)
	z.pump.run(t)
	assert.Equal(t, config.AgentProviderOpenAI, z.app.agentCfg.Provider, "a later search works")
	assert.Equal(t, config.AgentProviderOpenAI, z.app.agentPanel.Conversation().Info().Provider)
}

func TestFailedSwitchIsSaidDuringAConversation(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	z.app.agentCmd(cmd.NewInterpreter("agent use anthropic"))
	z.pump.run(t)
	z.pump.run(t)
	z.resolveE = errors.New("You have no credits remaining.")
	z.app.agentSlashCmd("/use openai")
	z.pump.run(t)
	z.pump.run(t)
	assert.Contains(t, z.flashed()[len(z.flashed())-1], "no credits")
	assert.Same(t, z.conv, z.app.agentPanel.Conversation(), "the conversation goes on")
	assert.Equal(t, 1, z.opens)
}

func TestLaterSwitchWinsOverAnEarlierOne(t *testing.T) {
	z := newZeroEnv(t, claude, gpt)
	release := make(chan struct{})
	z.app.agentResolve = func(_ context.Context, c *discover.Candidate, _ bool) (discover.Choice, error) {
		if c.ID == discover.Anthropic {
			<-release
		}
		return discover.Choice{Model: "of-" + c.ID}, nil
	}
	z.app.agentSlashCmd("/use anthropic")
	z.pump.run(t) // found; the pick hangs

	searching := make(chan struct{})
	z.app.agentFind = func(context.Context) []discover.Candidate {
		<-searching
		return z.found
	}
	z.app.agentSlashCmd("/use openai")
	close(release)
	z.pump.run(t) // the first pick ends during the second search
	assert.Empty(t, z.got, "the earlier switch is dropped")

	close(searching)
	z.pump.run(t)
	z.pump.run(t)
	require.Len(t, z.got, 1)
	assert.Equal(t, "of-openai", z.got[0].Model)
}
