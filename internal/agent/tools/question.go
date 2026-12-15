// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"fmt"
	"slices"
	"strings"

	"github.com/fraser-isbester/bosun/internal/agent"
)

// approval is the question about a set of changes. Nothing is left out of it:
// what the user is shown is what will run.
func (r *Registry) approval(live []*change) *agent.Approval {
	if len(live) == 1 {
		c := live[0]

		return &agent.Approval{
			Tool:     c.rec.Tool,
			Action:   agent.Action{Verb: c.rec.Verb, Object: c.rec.Object, Cluster: c.cluster, Mutating: c.rec.Mutating},
			Summary:  c.plan.summary,
			Detail:   c.plan.detail,
			CanTrust: !c.plan.noTrust,
		}
	}

	var (
		verbs  []string
		places []string
		canAll = true
	)
	act := agent.Action{Verb: verbChange}
	for _, c := range live {
		verbs = append(verbs, c.rec.Verb)
		if c.cluster != "" && !slices.Contains(act.Clusters, c.cluster) {
			act.Clusters = append(act.Clusters, c.cluster)
		}
		if !slices.Contains(places, c.lane()) {
			places = append(places, c.lane())
		}
		act.Mutating = act.Mutating || c.rec.Mutating
		canAll = canAll && !c.plan.noTrust
	}
	what := countVerbs(verbs)
	if len(what) == 1 {
		act.Verb = verbs[0]
	}
	act.Object = plural(len(live), "change")
	summary := act.Object
	if n := len(act.Clusters); n > 0 {
		summary += " on " + plural(n, "cluster")
	}
	summary += ": " + strings.Join(what, ", ")
	if len(places) == 1 && len(act.Clusters) == 1 {
		act.Cluster, act.Clusters = act.Clusters[0], nil
	}

	return &agent.Approval{
		Tool: toolBatch, Action: act, Summary: summary,
		Detail:   r.listing(live, places),
		CanTrust: canAll && act.Cluster != "",
	}
}

// countVerbs tells how many changes of each kind there are: "11 delete".
func countVerbs(verbs []string) []string {
	n := map[string]int{}
	var order []string
	for _, v := range verbs {
		if n[v] == 0 {
			order = append(order, v)
		}
		n[v]++
	}
	for i, v := range order {
		order[i] = fmt.Sprintf("%d %s", n[v], v)
	}

	return order
}

// listing lists all the changes by cluster, numbered in the order they run,
// then shows each in full.
func (r *Registry) listing(live []*change, places []string) string {
	aliases := r.o.Aliases()
	name := func(c *change) string {
		if a := aliases[c.cluster]; c.cluster != "" && a != "" && a != c.cluster {
			return fmt.Sprintf("%s (%s)", c.cluster, a)
		}

		return c.where()
	}
	var list, full strings.Builder
	for _, p := range places {
		var lines []string
		var title string
		for i, c := range live {
			if c.lane() != p {
				continue
			}
			title = name(c)
			line := fmt.Sprintf("%d. %s", i+1, strings.Join(strings.Fields(c.plan.summary), " "))
			lines = append(lines, "  "+line)
			fmt.Fprintf(&full, "\n== %s: %s ==\n%s\n", title, line, c.plan.detail)
		}
		fmt.Fprintf(&list, "%s: %s\n%s\n", title, plural(len(lines), "change"), strings.Join(lines, "\n"))
	}
	list.WriteString("They run in the order of the numbers. A failure stops the later changes of its cluster.\n")

	return strings.TrimRight(list.String()+full.String(), "\n")
}
