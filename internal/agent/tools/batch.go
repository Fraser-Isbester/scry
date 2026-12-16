// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/fraser-isbester/bosun/internal/agent"
)

const (
	toolBatch  = "apply_changes"
	verbChange = "change" // of changes of several kinds
	// maxChanges bounds a set. All of it is listed to the user.
	maxChanges = 200
	// maxPlans is how many changes of a set are dry-run at a time.
	maxPlans = 8

	wordDone = "done"
)

// changeArg is one change of a set: a write tool and its arguments.
type changeArg struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// batchTool takes a set of changes for the write tools that are listed.
func batchTool(writes []string) *tool {
	item := map[string]any{
		keyType: typeObject, keyAdditional: false, "required": []string{"tool", "args"},
		"properties": props{
			"tool": sEnum("The tool that makes the change.", writes...),
			"args": {keyType: typeObject, keyDescription: "The arguments of that tool, as when it is called on its own, cluster included."},
		},
	}

	return &tool{
		name: toolBatch,
		desc: "Make several changes, on one or many clusters, as one job with one approval. Use it whenever a job needs more than one change. " +
			"Find everything the job is about first, then pass the whole set. All changes are checked with a dry run before any is made; " +
			"if one cannot be made, the set is refused and nothing is changed. They run in order. A change that fails stops the later ones of its cluster, " +
			"other clusters go on: for a staged rollout, pass one set per stage. Name each object once: merge what changes in it into one patch. " +
			"Objects for a namespace that does not exist yet need the namespace made first, by a call of its own.",
		required: []string{"changes"},
		props: props{"changes": {
			keyType: typeArray, keyDescription: "The changes, in the order they are made.", keyItems: item, "minItems": 1, "maxItems": maxChanges,
		}},
		mutating: true,
		batch:    true,
		describe: func(*args) (string, string) { return verbChange, "" },
	}
}

// describeSet summarizes a set, from arguments that may be incomplete.
func (r *Registry) describeSet(a *args) agent.Action {
	act := agent.Action{Verb: verbChange, Mutating: true}
	var verbs []string
	for _, ch := range a.Changes {
		t, ok := r.byName[ch.Tool]
		if !ok || t.batch {
			continue
		}
		one := r.Describe(agent.ToolCall{Name: ch.Tool, Args: ch.Args})
		act.Object = one.Object
		verbs = append(verbs, one.Verb)
		if one.Cluster != "" {
			act.Clusters = append(act.Clusters, one.Cluster)
		}
	}
	if len(a.Changes) != 1 {
		act.Object = plural(len(a.Changes), "change")
	}
	slices.Sort(verbs)
	if vv := slices.Compact(verbs); len(vv) == 1 {
		act.Verb = vv[0]
	}
	slices.Sort(act.Clusters)
	act.Clusters = slices.Compact(act.Clusters)

	return act
}

// stageSet plans every change of a set. One that cannot be made ends them all:
// the user is asked about the whole job or not at all.
func (r *Registry) stageSet(ctx context.Context, t *tool, call agent.ToolCall) *staged {
	whole := &change{ctx: ctx, r: r, start: r.o.Now(), rec: r.newRecord(call)}
	s := &staged{ctx: ctx, callID: call.ID}
	s.result = func() agent.ToolResult {
		if whole.res == nil {
			whole.safely(func() { whole.end(r.outcome(s, whole.rec)) })
		}
		r.finish(whole.rec, whole.res, whole.start)

		return *whole.res
	}
	refuse := func(reason string) { whole.end(r.refuse(ctx, whole.rec, reason)) }

	var a args
	if err := validate(t.compiled, call.Args); err != nil {
		refuse(err.Error())
	} else if err := json.Unmarshal(call.Args, &a); err != nil {
		refuse("invalid arguments: " + err.Error())
	}
	if whole.res != nil {
		s.plan = func() {}
		return s
	}

	// The changes report to nobody: the call speaks for all of them.
	quiet := agent.WithReporter(ctx, nil)
	for i, ch := range a.Changes {
		s.changes = append(s.changes, r.newChange(quiet, r.byName[ch.Tool], agent.ToolCall{ID: fmt.Sprintf("%s.%d", call.ID, i+1), Name: ch.Tool, Args: ch.Args}))
	}
	s.plan = func() {
		whole.res = nil
		whole.rec.Decision, whole.rec.Outcome, whole.rec.Reason = DecisionNA, "", ""
		planAll(s.changes)
		problems := problemsOf(s.changes)
		if n, capped := r.left(); capped && len(s.live()) > n {
			problems = append(problems, fmt.Sprintf("%d changes are left in the budget of this session, and the set has %d", n, len(s.live())))
		}
		switch {
		case ctx.Err() != nil:
			whole.end(r.canceled(whole.rec))
		case len(problems) > 0:
			refuse("nothing was changed and nobody was asked: the set cannot be made as it is. Fix it, or leave out what cannot be changed and say so.\n" +
				scrubText(strings.Join(problems, "\n")))
		default:
			return
		}
		for _, c := range s.live() {
			c.skip("another change of the set cannot be made")
		}
	}
	s.plan()

	return s
}

func planAll(cc []*change) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxPlans)
	for _, c := range cc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c.stage()
		}()
	}
	wg.Wait()
}

// problemsOf lists why changes cannot be made, and which are about one object.
func problemsOf(cc []*change) []string {
	var out []string
	first := map[string]int{}
	for i, c := range cc {
		if c.res != nil {
			if c.res.IsError {
				out = append(out, fmt.Sprintf("%d. %s: %s", i+1, c.where(), c.res.Text))
				continue
			}
		}
		for _, t := range c.targets {
			key := c.cluster + "/" + t
			if j, dup := first[key]; dup && j != i {
				out = append(out, fmt.Sprintf("changes %d and %d are both about one object (%s): merge them into one patch", j+1, i+1, c.rec.Object))
				break
			}
			first[key] = i
		}
	}

	return out
}

// where names the cluster of a change.
func (c *change) where() string {
	if c.cluster == "" {
		return c.rec.Object
	}

	return c.cluster
}

// outcome tells what became of each change of a set: first one line each, then
// what some had to say at length.
func (r *Registry) outcome(s *staged, rec *Record) agent.ToolResult {
	var (
		lines, long []string
		done, bad   int
		last        *Record
		// For a result that is too long: what became of which numbers.
		words, failures []string
		became          = map[string][]int{}
	)
	for i, c := range s.changes {
		word := wordDone
		switch {
		case c.rec.Outcome == OutcomeCanceled && c.started:
			word = "CANCELED, it may have been made"
		case c.rec.Outcome == OutcomeSkipped || c.rec.Outcome == OutcomeCanceled:
			word = "NOT RUN"
		case c.rec.Outcome == OutcomeDenied:
			word = "DENIED"
		case c.bad():
			word = "FAILED"
		case c.plan == nil:
			word = "no change"
		}
		switch {
		case c.bad():
			bad++
		case c.plan != nil:
			done++
		}
		if c.plan != nil && c.rec.Decision != DecisionNA {
			last = c.rec
		}
		line := fmt.Sprintf("%d. %s: %s: %s", i+1, c.where(), word, strings.TrimPrefix(firstLine(c.res.Text), "not run: "))
		lines = append(lines, line)
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
		became[word] = append(became[word], i+1)
		if c.bad() && c.rec.Outcome != OutcomeSkipped {
			failures = append(failures, line)
		}
		if strings.Contains(strings.TrimSpace(c.res.Text), "\n") {
			long = append(long, fmt.Sprintf("== %d ==\n%s", i+1, c.res.Text))
		}
	}
	if last != nil {
		rec.Decision, rec.DecidedBy, rec.Mode, rec.Gatekeeper = last.Decision, last.DecidedBy, last.Mode, last.Gatekeeper
		rec.Reason = last.Reason
	}
	head := fmt.Sprintf("%d of %s made", done, plural(len(s.changes), "change"))
	res := r.result(strings.Join(slices.Concat([]string{head}, lines, long), "\n"))
	if res.Truncated {
		// Names can be long and many. The numbers always fit, and come first.
		short := []string{head}
		for _, w := range words {
			short = append(short, w+": "+ranges(became[w]))
		}
		top := strings.Join(short, "\n")
		rest, _ := capText(scrubText(strings.Join(slices.Concat(failures, long, lines), "\n")), max(r.o.MaxResultBytes-len(top), 0))
		res.Text = top + "\n" + rest
	}
	if bad == 0 {
		rec.Outcome = OutcomeOK
		agent.Report(s.ctx, agent.ToolDone, head)

		return res
	}
	res.IsError = true
	switch {
	case rec.Decision == DecisionDenied:
		rec.Outcome = OutcomeDenied
		res.Text = "the user denied these changes. Nothing was changed."
	case s.ctx.Err() != nil:
		rec.Outcome = OutcomeCanceled
	case rec.Decision != DecisionRefused:
		agent.Report(s.ctx, agent.ToolFailed, head)
	}

	return res
}

// ranges writes ascending numbers shortly: "1-3, 5".
func ranges(nn []int) string {
	var out []string
	for i := 0; i < len(nn); {
		j := i
		for j+1 < len(nn) && nn[j+1] == nn[j]+1 {
			j++
		}
		if i == j {
			out = append(out, strconv.Itoa(nn[i]))
		} else {
			out = append(out, fmt.Sprintf("%d-%d", nn[i], nn[j]))
		}
		i = j + 1
	}

	return strings.Join(out, ", ")
}
