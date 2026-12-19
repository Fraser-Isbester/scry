// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/render"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/fraser-isbester/bosun/internal/ui/dialog"
)

// contextsKey opens the Contexts view with the clusters that can't be reached
// first. Ctrl-V is free: no view binds it, and no terminal keeps it.
const contextsKey = tcell.KeyCtrlV

// headerKeyer is implemented by a view that names the keys the header shows
// for it, most useful first. Each is the name of a key the view binds, as the
// menu writes it ("l", "Ctrl-D"); one the view does not bind, because the
// context is read-only or the cluster can't do it, is skipped.
type headerKeyer interface {
	HeaderKeys() []string
}

func (a *App) slimHeader() *ui.Header {
	return a.Views()["slimHeader"].(*ui.Header)
}

// headerData tells the header what only the app knows. It runs on the UI
// goroutine, at every draw, and does not wait for anything.
func (a *App) headerData() ui.HeaderData {
	d := ui.HeaderData{
		Context:   a.Config.ActiveContextName(),
		Namespace: a.Config.ActiveNamespace(),
		Keys:      a.headerKeys(),
		AskAgent:  a.agentBody != nil,
		Agent:     a.headerAgent(),
		AgentOpen: a.agentBody != nil && a.agentBody.shown,
	}
	if d.Agent != ui.AgentNone && a.agentMode != agent.ModeSafety {
		d.AgentMode, d.AgentDanger = a.agentMode.String(), a.agentMode == agent.ModeDanger
	}
	if !a.multiCluster() {
		d.Access = ui.AccessRW
		if a.Config.IsReadOnly() {
			d.Access = ui.AccessRO
		}
	}

	return d
}

// headerKeys picks the keys of the line below the clusters.
func (a *App) headerKeys() []ui.HeaderKey {
	if a.agentFocused() {
		return ui.HintKeys(a.agentPanel.Hints())
	}
	top := a.Content.Top()
	if top == nil {
		return nil
	}
	hh := top.Hints()
	if k, ok := top.(headerKeyer); ok {
		if keys := ui.PickHeaderKeys(hh, k.HeaderKeys(), a.Config.IsReadOnly()); len(keys) > 0 {
			return keys
		}
	}

	return ui.FallbackHeaderKeys(hh)
}

// headerAgent tells what the agent does: waiting for an approval comes before
// a turn that runs, which comes before nothing.
func (a *App) headerAgent() ui.AgentPhase {
	if a.agentBody == nil {
		return ui.AgentNone
	}
	panels := make([]*agentPanel, 0, len(a.agentSessions)+1)
	panels = append(panels, a.agentPanel)
	for _, s := range a.agentSessions {
		panels = append(panels, s.Panel)
	}
	phase := ui.AgentIdle
	for _, p := range panels {
		switch {
		case p == nil:
		case p.pendingApproval != nil:
			return ui.AgentApproval
		case p.Busy():
			phase = ui.AgentWorking
		}
	}
	// The approval of a change that is not for the panel is a dialog.
	if dialog.ApprovalOpen(a.Main) {
		return ui.AgentApproval
	}

	return phase
}

// headerAccess tells whether the clusters of a meta can be written to. Read-only
// is per context: a fleet of both kinds is mixed. It may read the files of the
// contexts, so it runs when the cluster info arrives, never while drawing.
func (a *App) headerAccess(m *model.ClusterMeta) ui.Access {
	if m == nil || m.Fleet == nil || len(m.Fleet.Members) == 0 {
		if a.Config.IsReadOnly() {
			return ui.AccessRO
		}

		return ui.AccessRW
	}
	var ro, rw int
	for i := range m.Fleet.Members {
		if a.Config.IsReadOnlyFor(m.Fleet.Members[i].Name) {
			ro++
		} else {
			rw++
		}
	}
	switch {
	case ro > 0 && rw > 0:
		return ui.AccessMixed
	case ro > 0:
		return ui.AccessRO
	default:
		return ui.AccessRW
	}
}

// contextsByReachCmd opens the Contexts view with the clusters that can't be
// reached first, wherever the user is.
func (a *App) contextsByReachCmd(evt *tcell.EventKey) *tcell.EventKey {
	if a.Prompt().InCmdMode() {
		return evt
	}
	if _, ok := a.Content.Top().(*Context); !ok {
		a.gotoResource(client.CtGVR.String(), "", false, true)
	}
	if c, ok := a.Content.Top().(*Context); ok {
		c.sortByReach()
	}

	return nil
}

func (c *Context) sortByReach() {
	c.GetTable().SortBy(render.ReachCol, true)
}

// ------------------------------------------------------------ keys per view

// HeaderKeys names the keys the header offers for pods.
func (*Pod) HeaderKeys() []string { return []string{"l", "s", "d", "y", "e"} }

// HeaderKeys names the keys the header offers for containers.
func (*Container) HeaderKeys() []string { return []string{"l", "s", "a", "p", "f"} }

// HeaderKeys names the keys the header offers for deployments.
func (*Deploy) HeaderKeys() []string { return workloadHeaderKeys }

// HeaderKeys names the keys the header offers for stateful sets.
func (*StatefulSet) HeaderKeys() []string { return workloadHeaderKeys }

// HeaderKeys names the keys the header offers for daemon sets.
func (*DaemonSet) HeaderKeys() []string { return workloadHeaderKeys }

var workloadHeaderKeys = []string{"d", "l", "r", "y", "e"}

// HeaderKeys names the keys the header offers for services.
func (*Service) HeaderKeys() []string { return []string{"d", "y", "e", "l", "f"} }

// HeaderKeys names the keys the header offers for nodes.
func (*Node) HeaderKeys() []string { return []string{"d", "y", "c", "u", "r"} }

// HeaderKeys names the keys the header offers for namespaces.
func (*Namespace) HeaderKeys() []string { return []string{"u", "d", "y", "e"} }

// HeaderKeys names the keys the header offers for contexts.
func (*Context) HeaderKeys() []string {
	return []string{tcell.KeyNames[contextsKey], "u", "space", "r", "Ctrl-D"}
}

// HeaderKeys names the keys the header offers for fleets.
func (*Fleets) HeaderKeys() []string { return []string{"Enter"} }

// HeaderKeys names the keys the header offers for logs.
func (*Log) HeaderKeys() []string { return []string{"s", "w", "t", "f", "c"} }
