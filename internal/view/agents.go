// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/render"
	"github.com/fraser-isbester/bosun/internal/ui"
)

const agentStatusIdle = "idle"

// Agents presents active agent sessions as a first-class table view.
type Agents struct {
	ResourceViewer
}

// NewAgents returns a new agent sessions viewer.
func NewAgents(gvr *client.GVR) ResourceViewer {
	a := Agents{ResourceViewer: NewBrowser(gvr)}
	a.GetTable().SetEnterFn(a.focusSession)
	a.SetContextFn(a.agentContext)
	a.AddBindKeysFn(a.bindKeys)
	a.GetTable().SetSortCol("SESSION", true)

	return &a
}

func (a *Agents) bindKeys(aa *ui.KeyActions) {
	aa.Delete(ui.KeyShiftA)
	hintEnter(aa, "Focus")
	aa.Add(ui.KeyN, ui.NewKeyAction("New", a.newCmd, true))
	aa.Add(tcell.KeyCtrlD, ui.NewKeyAction("Kill", a.closeCmd, true))
}

func (a *Agents) agentContext(ctx context.Context) context.Context {
	return render.WithAgentCatalog(ctx, a.listEntries)
}

func (a *Agents) listEntries() []*render.AgentEntry {
	app := a.App()
	if app == nil {
		return nil
	}
	return app.listAgentSessions()
}

func (a *Agents) focusSession(app *App, _ ui.Tabular, _ *client.GVR, id string) {
	if id == "" || app == nil {
		return
	}
	if err := app.focusAgentSession(id); err != nil {
		app.Flash().Err(err)
		return
	}
	a.Refresh()
}

func (a *Agents) closeCmd(evt *tcell.EventKey) *tcell.EventKey {
	id := a.GetTable().GetSelectedItem()
	if id == "" {
		return evt
	}
	app := a.App()
	if app == nil {
		return nil
	}

	if err := app.closeAgentSession(id); err != nil {
		app.Flash().Err(err)
		return nil
	}
	app.Flash().Infof("Killed agent session %s", id)
	a.Refresh()

	return nil
}

func (a *Agents) newCmd(*tcell.EventKey) *tcell.EventKey {
	app := a.App()
	if app == nil {
		return nil
	}
	app.newAgentSession()
	a.Refresh()

	return nil
}
