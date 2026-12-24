// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fraser-isbester/scry/internal/agent"
)

var _ agent.ToolSet = (*NavigateTools)(nil)

// NavigateTools exposes the navigate_view tool for driving the scry UI.
type NavigateTools struct {
	nav   agent.Navigator
	specs []agent.ToolSpec
}

const (
	argClearFilter = "clear_filter"
	argFaultsOnly  = "faults_only"
	argSortColumn  = "sort_column"
	argSortAsc     = "sort_asc"
	argWide        = "wide"
	argGrouped     = "grouped"
	argBack        = "back"
)

type navArgs struct {
	View        string `json:"view"`
	Cluster     string `json:"cluster"`
	Namespace   string `json:"namespace"`
	Resource    string `json:"resource"`
	Filter      string `json:"filter"`
	ClearFilter bool   `json:"clear_filter"`
	FaultsOnly  *bool  `json:"faults_only"`
	SortColumn  string `json:"sort_column"`
	SortAsc     *bool  `json:"sort_asc"`
	Wide        *bool  `json:"wide"`
	Grouped     *bool  `json:"grouped"`
	Back        bool   `json:"back"`
}

// NewNavigateTools returns a ToolSet that exposes navigate_view when nav is non-nil.
func NewNavigateTools(nav agent.Navigator) *NavigateTools {
	if nav == nil {
		return nil
	}
	schema := objectSchema(nil, props{
		argView:      sStr("Target scry view or command, e.g. pods, deploy, logs, yaml, describe, events, flow, gpu, drift, watches, perms, agents."),
		argCluster:   sStr("Optional kube context name, primary cluster, or fleet expression (e.g. prod, a,b, +dev, -dev, all) to switch or adjust the fleet."),
		argNamespace: sStr(`Optional namespace to scope the view to; use "all" for all namespaces.`),
		argResource: sStr("Optional resource reference for logs, yaml, or describe views: kind/name, kind/namespace/name, namespace/name, or name " +
			"(e.g. deployment/account-linking, pod/api-0, prod/api-0). Defaults to pod if kind is omitted."),
		argFilter: sStr("Optional Scry table filter expression: regex (/pat or pat), inverse regex (/!pat), label selector (-l k=v), or fuzzy (-f pat). " +
			"Do NOT use kubectl field selectors like status!=Running; use faults_only: true to show only unhealthy/non-ready resources."),
		argClearFilter: sBool("If true, clear the active filter on the current view."),
		argFaultsOnly:  sBool("If set, enable (true) or disable (false) faults-only filtering (Ctrl-Z) on the current table view to show only unhealthy/non-ready resources."),
		argSortColumn:  sStr("Optional column name to sort the current table view by (e.g. NAME, STATUS, AGE, CPU, MEM)."),
		argSortAsc:     sBool("Sort direction when sort_column is set: true for ascending (default), false for descending."),
		argWide:        sBool("If set, enable (true) or disable (false) wide columns on the current table view."),
		argGrouped:     sBool("If set, enable (true) or disable (false) grouped fleet rows across clusters."),
		argBack:        sBool("If true, navigate back to the previous view in the stack."),
	})

	return &NavigateTools{
		nav: nav,
		specs: []agent.ToolSpec{
			{
				Name: toolNavigate,
				Description: "Drive the scry UI session: open a view (pods, deploy, logs, yaml, describe, events, flow, gpu, drift, watches, perms, agents), " +
					"open interleaved workload logs/describe/yaml (e.g. view: \"logs\", resource: \"deployment/<name>\", namespace: \"<ns>\"), " +
					"set or clear a filter, toggle faults_only (Ctrl-Z) for unhealthy/non-ready resources, sort a table, toggle wide or grouped rows, " +
					"switch or adjust the fleet (@a,b, @+dev, @-dev) or primary cluster, or go back.",
				InputSchema: schema,
				Mutating:    false,
			},
		},
	}
}

// Specs implements agent.ToolSet.
func (n *NavigateTools) Specs() []agent.ToolSpec {
	if n == nil {
		return nil
	}

	return n.specs
}

func normalizeNavNamespace(ns string) string {
	ns = strings.TrimSpace(ns)
	switch strings.ToLower(ns) {
	case "all", "-", "*", "all-namespaces":
		return "all"
	default:
		return ns
	}
}

// Describe implements agent.ToolSet.
func (*NavigateTools) Describe(c agent.ToolCall) agent.Action {
	var a navArgs
	_ = json.Unmarshal(c.Args, &a)
	ns := normalizeNavNamespace(a.Namespace)
	var parts []string
	if a.Back {
		parts = append(parts, "back")
	}
	if v := strings.TrimSpace(a.View); v != "" {
		obj := v
		if ns != "" {
			obj += " " + ns
		}
		if a.Resource != "" {
			obj += "/" + a.Resource
		}
		parts = append(parts, obj)
	} else if ns != "" {
		parts = append(parts, "ns="+ns)
	}
	if a.ClearFilter {
		parts = append(parts, "clear-filter")
	} else if a.Filter != "" {
		parts = append(parts, "/"+strings.TrimPrefix(a.Filter, "/"))
	}
	if a.FaultsOnly != nil {
		parts = append(parts, fmt.Sprintf("faults_only=%t", *a.FaultsOnly))
	}
	if col := strings.TrimSpace(a.SortColumn); col != "" {
		dir := "asc"
		if a.SortAsc != nil && !*a.SortAsc {
			dir = "desc"
		}
		parts = append(parts, "sort="+col+":"+dir)
	}
	if a.Wide != nil {
		parts = append(parts, fmt.Sprintf("wide=%t", *a.Wide))
	}
	if a.Grouped != nil {
		parts = append(parts, fmt.Sprintf("grouped=%t", *a.Grouped))
	}

	return agent.Action{
		Verb:    "navigate",
		Object:  strings.TrimSpace(strings.Join(parts, " ")),
		Cluster: strings.TrimSpace(a.Cluster),
	}
}

// Call implements agent.ToolSet.
func (n *NavigateTools) Call(ctx context.Context, c agent.ToolCall) agent.ToolResult {
	if c.Name != toolNavigate {
		return callError(c.ID, fmt.Sprintf("unknown tool %q", c.Name))
	}
	if n == nil || n.nav == nil {
		return callError(c.ID, "navigation is unavailable")
	}
	var a navArgs
	if len(c.Args) > 0 {
		if err := json.Unmarshal(c.Args, &a); err != nil {
			return callError(c.ID, fmt.Sprintf("invalid arguments: %v", err))
		}
	}
	target := agent.NavTarget{
		View:        strings.TrimSpace(a.View),
		Cluster:     strings.TrimSpace(a.Cluster),
		Namespace:   normalizeNavNamespace(a.Namespace),
		Resource:    strings.TrimSpace(a.Resource),
		Filter:      strings.TrimSpace(a.Filter),
		ClearFilter: a.ClearFilter,
		FaultsOnly:  a.FaultsOnly,
		SortColumn:  strings.TrimSpace(a.SortColumn),
		SortAsc:     a.SortAsc,
		Wide:        a.Wide,
		Grouped:     a.Grouped,
		Back:        a.Back,
	}
	if target.View == "" && target.Cluster == "" && target.Namespace == "" &&
		target.Filter == "" && !target.ClearFilter && target.FaultsOnly == nil &&
		target.SortColumn == "" && target.Wide == nil && target.Grouped == nil && !target.Back {
		return callError(c.ID, "invalid arguments: at least one navigation action is required")
	}

	nctx, cancel := context.WithTimeout(ctx, viewTimeout)
	defer cancel()
	if err := n.nav.Navigate(nctx, &target); err != nil {
		return callError(c.ID, fmt.Sprintf("navigate_view failed: %v", err))
	}

	var parts []string
	if target.Back {
		parts = append(parts, "back")
	}
	if target.View != "" {
		parts = append(parts, "view="+target.View)
	}
	if target.Cluster != "" {
		parts = append(parts, "cluster="+target.Cluster)
	}
	if target.Namespace != "" {
		parts = append(parts, "namespace="+target.Namespace)
	}
	if target.Resource != "" {
		parts = append(parts, "resource="+target.Resource)
	}
	if target.ClearFilter {
		parts = append(parts, "clear_filter=true")
	} else if target.Filter != "" {
		parts = append(parts, "filter="+target.Filter)
	}
	if target.FaultsOnly != nil {
		parts = append(parts, fmt.Sprintf("faults_only=%t", *target.FaultsOnly))
	}
	if target.SortColumn != "" {
		dir := "asc"
		if target.SortAsc != nil && !*target.SortAsc {
			dir = "desc"
		}
		parts = append(parts, "sort="+target.SortColumn+":"+dir)
	}
	if target.Wide != nil {
		parts = append(parts, fmt.Sprintf("wide=%t", *target.Wide))
	}
	if target.Grouped != nil {
		parts = append(parts, fmt.Sprintf("grouped=%t", *target.Grouped))
	}

	return agent.ToolResult{
		CallID: c.ID,
		Text:   "navigated: " + strings.Join(parts, " "),
	}
}
