// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/agent/discover"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/model"
)

const cmdMode = "mode"

// agentModeCmd runs `mode [safety|auto|danger]`. It returns false if there is no such mode.
func (a *App) agentModeCmd(name string) bool {
	if name == "" {
		if a.agentPanel != nil {
			a.agentPanel.addNotice(agent.NoticeInfo, "Mode: "+a.agentMode.String()+" — "+modeText(a.agentMode))
		}
		a.agentFlash(model.FlashInfo, "agent: the mode is "+a.agentMode.String()+": "+modeText(a.agentMode))

		return true
	}
	m, ok := agent.ParseMode(name)
	if ok {
		a.agentSetMode(m)
	}

	return ok
}

// agentAutoCmd runs `auto [on|off]`, a shorthand for the modes auto and safety.
// Without a word it switches between them. It returns false for any other word.
func (a *App) agentAutoCmd(word string) bool {
	m := agent.ModeAuto
	switch word {
	case "":
		if a.agentMode == agent.ModeAuto {
			m = agent.ModeSafety
		}
	case wordOn:
	case wordOff:
		m = agent.ModeSafety
	default:
		return false
	}
	a.agentSetMode(m)

	return true
}

// agentSetMode sets who approves changes, in every session and in those to
// come. It is not saved: bosun always starts in safety mode.
func (a *App) agentSetMode(m agent.Mode) {
	if !a.ensureAgent() {
		return
	}
	if err := a.applyMode(m); err != nil {
		a.agentFlash(model.FlashErr, "agent: "+m.String()+" mode: "+err.Error())

		return
	}
	level := model.FlashInfo
	if m != agent.ModeSafety {
		level = model.FlashWarn
	}
	a.agentFlash(level, "agent: "+m.String()+" mode: "+modeText(m))
}

// applyMode puts every session in a mode, or all of them back in safety mode if
// one refuses: no session may be in another mode than the one shown.
func (a *App) applyMode(m agent.Mode) error {
	a.agentMode = m
	for _, s := range a.agentSessions {
		if s.Conv == nil {
			continue
		}
		if err := s.Conv.SetMode(m); err != nil {
			if m != agent.ModeSafety {
				_ = a.applyMode(agent.ModeSafety)
			}

			return err
		}
	}

	return nil
}

// modeText says what a mode does.
func modeText(m agent.Mode) string {
	switch m {
	case agent.ModeAuto:
		return "a gatekeeper model lets through what you asked for, deletes included, and asks you about the rest"
	case agent.ModeDanger:
		return "nothing asks, deletes included. Read-only clusters stay read-only"
	default:
		return "every change asks first"
	}
}

// modeTag names the mode at the right of the line above the input, where it
// is in sight while typing. Danger mode is loud; the others are quiet.
func (p *agentPanel) modeTag() (string, tcell.Style) {
	th := p.th
	switch {
	case p.conv == nil:
		return "", th.dim
	case !p.info.WritesEnabled:
		return "read-only", th.dim
	case p.info.Mode == agent.ModeAuto:
		return "auto", th.base.Foreground(p.host.styles.Frame().Status.ModifyColor.Color())
	case p.info.Mode == agent.ModeDanger:
		return "danger", th.errorStyle.Bold(true)
	default:
		return "safety", th.dim
	}
}

// trustTitle names the trusted contexts in the title of the panel.
func (p *agentPanel) trustTitle() string {
	if len(p.info.AutoApproved) == 0 || p.info.Mode == agent.ModeDanger {
		return ""
	}

	return fmt.Sprintf(" [::d]·[-::-] [%s::]trusted: %s[-::-]",
		p.host.styles.Frame().Status.ModifyColor.String(), tview.Escape(strings.Join(p.info.AutoApproved, ",")))
}

// agentLightModel returns what finds the model of the gatekeeper, among those
// that the credentials of the conversation can call.
func (a *App) agentLightModel(cfg *config.Agent) func(context.Context) (string, error) {
	if cfg == nil {
		return nil
	}
	cat := a.catalog()
	cand := discover.Candidate{ID: "gatekeeper:" + cfg.Provider + ":" + cfg.APIKeyEnv + ":" + cfg.APIKeyCommand, Label: cfg.Provider, Config: *cfg}

	return func(ctx context.Context) (string, error) {
		id, err := cat.Light(ctx, &cand)
		if errors.Is(err, discover.ErrNoModel) {
			// That is an answer, to be remembered. Other errors are tried again.
			return "", nil
		}

		return id, err
	}
}
