// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"fmt"
	"slices"
	"strings"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/client"
)

const clusterPickerKey = "cluster-picker"

// expandGroupSelections replaces any group row FQN in paths with the
// cluster-qualified paths of its members that have the object. When at least
// one group row is expanded, clusters lists the unique cluster labels affected
// in order. If a group row has unresolved (syncing/unreachable) members or no
// cluster that answers, it flashes an error naming them and returns ok=false.
func (a *App) expandGroupSelections(tm any, paths []string) (expanded, clusters []string, ok bool) {
	expanded, clusters, _, ok = a.expandGroupSelectionsWithMap(tm, paths)
	return expanded, clusters, ok
}

// expandGroupSelectionsWithMap is like expandGroupSelections and also returns
// the mapping from each original group FQN to its expanded member paths.
func (a *App) expandGroupSelectionsWithMap(tm any, paths []string) (expanded, clusters []string, groupMembers map[string][]string, ok bool) {
	var sawGroup bool
	seenCluster := make(map[string]struct{})
	for _, p := range paths {
		if !client.IsGroupFQN(p) {
			expanded = append(expanded, p)
			continue
		}
		sawGroup = true
		g, found := a.groupOf(tm, p)
		if !found {
			return nil, nil, nil, false
		}
		var unresolved []string
		for _, m := range g.Members {
			if !m.has() {
				unresolved = append(unresolved, a.clusterLabel(m.Cluster))
			}
		}
		if len(unresolved) > 0 {
			name := strings.TrimPrefix(g.Path, client.ClusterScope+"/")
			a.Flash().Errf("%s has unresolved clusters (%s): wait for them to sync or use Shift-G for per-cluster rows", name, strings.Join(unresolved, ", "))
			return nil, nil, nil, false
		}
		have := g.have()
		if len(have) == 0 {
			a.Flash().Errf("%s is on no cluster that answers", strings.TrimPrefix(g.Path, client.ClusterScope+"/"))
			return nil, nil, nil, false
		}
		if groupMembers == nil {
			groupMembers = make(map[string][]string)
		}
		for _, m := range have {
			expanded = append(expanded, m.Path)
			groupMembers[p] = append(groupMembers[p], m.Path)
			lbl := a.clusterLabel(m.Cluster)
			if _, exists := seenCluster[lbl]; !exists {
				seenCluster[lbl] = struct{}{}
				clusters = append(clusters, lbl)
			}
		}
	}
	if !sawGroup {
		return paths, nil, nil, true
	}

	return expanded, clusters, groupMembers, true
}

// groupConfirmMsg formats a confirmation message for a fan-out mutation that
// expanded one or more group rows, naming every affected cluster.
func groupConfirmMsg(verb, resource string, origPaths, expanded, clusters []string) string {
	clusterWord := "clusters"
	if len(clusters) == 1 {
		clusterWord = "cluster"
	}
	list := strings.Join(clusters, ", ")
	if len(origPaths) == 1 && client.IsGroupFQN(origPaths[0]) {
		name := strings.TrimPrefix(client.GroupPath(origPaths[0]), client.ClusterScope+"/")
		return fmt.Sprintf("%s %s %s on %d %s (%s)?", verb, resource, name, len(clusters), clusterWord, list)
	}

	return fmt.Sprintf("%s %d %s across %d %s (%s)?", verb, len(expanded), resource, len(clusters), clusterWord, list)
}

// pickGroupCluster opens a modal picker for the clusters of a group row and
// invokes onPick with the chosen member's cluster-qualified path. If only one
// cluster has the object, onPick is called directly without prompting.
func (a *App) pickGroupCluster(tm any, action, id string, onPick func(memberPath string)) {
	g, ok := a.groupOf(tm, id)
	if !ok {
		return
	}
	have := g.have()
	if len(have) == 0 {
		a.Flash().Errf("%s is on no cluster that answers", strings.TrimPrefix(g.Path, client.ClusterScope+"/"))
		return
	}
	if len(have) == 1 {
		onPick(have[0].Path)
		return
	}

	labels := make([]string, len(have))
	for i, m := range have {
		labels[i] = a.clusterLabel(m.Cluster)
	}
	selected := 0

	styles := a.Styles.Dialog()
	f := tview.NewForm()
	f.SetItemPadding(0)
	f.SetButtonsAlign(tview.AlignCenter).
		SetButtonBackgroundColor(styles.ButtonBgColor.Color()).
		SetButtonTextColor(styles.ButtonFgColor.Color()).
		SetLabelColor(styles.LabelFgColor.Color()).
		SetFieldTextColor(styles.FieldFgColor.Color())

	f.AddDropDown("Cluster:", labels, 0, func(_ string, idx int) {
		if idx >= 0 && idx < len(have) {
			selected = idx
		}
	})
	dismiss := func() {
		a.Content.RemovePage(clusterPickerKey)
	}
	f.AddButton("Cancel", dismiss)
	f.AddButton("OK", func() {
		dismiss()
		if selected >= 0 && selected < len(have) {
			onPick(have[selected].Path)
		}
	})
	for i := range 2 {
		if b := f.GetButton(i); b != nil {
			b.SetBackgroundColorActivated(styles.ButtonFocusBgColor.Color())
			b.SetLabelColorActivated(styles.ButtonFocusFgColor.Color())
		}
	}

	title := strings.ToUpper(action[:1]) + action[1:]
	name := strings.TrimPrefix(g.Path, client.ClusterScope+"/")
	modal := tview.NewModalForm("<"+title+">", f)
	modal.SetText(fmt.Sprintf("Select cluster for %s %s:", action, name))
	modal.SetDoneFunc(func(int, string) {
		dismiss()
	})
	a.Content.AddPage(clusterPickerKey, modal, false, false)
	a.Content.ShowPage(clusterPickerKey)
}

// hasGroupSelection returns true if any path in paths is a group row FQN.
func hasGroupSelection(paths []string) bool {
	return slices.ContainsFunc(paths, client.IsGroupFQN)
}
