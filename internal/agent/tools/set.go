// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
)

var (
	_ agent.Stager = (*Registry)(nil)
	_ agent.Staged = (*staged)(nil)
)

// change is one change on its way from the guard to the audit log.
type change struct {
	ctx      context.Context
	r        *Registry
	rec      *Record
	start    time.Time
	cluster  string // blank for a tool of an external server
	external bool
	// object is what the user is shown. The record has it without arguments.
	object string
	// mode is the one that was on when the change was asked for.
	mode  agent.Mode
	since int // see strictestSince
	// prepare plans the change, checking first that it may be made at all.
	prepare func(ctx context.Context) (*plan, error)
	// check tells, right before it runs, whether it still may be made. The user
	// may have taken long to answer.
	check func() error
	// run makes it.
	run func(ctx context.Context, p *plan) agent.ToolResult

	plan *plan
	// targets are the objects it is about, also if it has no effect on them now:
	// it may have one after another change.
	targets []string
	// res is set once the change ended, in whatever way.
	res *agent.ToolResult
	// unplanned is set if the dry run failed, and not the guard: the change may
	// be possible once another was made.
	unplanned bool
	// started is set once the change was sent.
	started bool
	// failed is set if a command ran and did not work: its output is the result.
	failed bool
	// recorded is set once the change is in the audit log.
	recorded bool
}

// errPlan is a plan that failed, as opposed to a change that is not allowed.
type errPlan struct{ error }

// end settles the outcome of a change. The first one stands.
func (c *change) end(res agent.ToolResult) {
	if c.res == nil {
		c.res = &res
	}
}

// safely runs a step of the change. A panic ends the change, not bosun.
func (c *change) safely(f func()) {
	defer func() {
		if p := recover(); p != nil {
			c.broke(p)
		}
	}()
	f()
}

// record writes the change to the audit log, once.
func (c *change) record() {
	if c.recorded {
		return
	}
	c.recorded = true
	c.r.finish(c.rec, c.res, c.start)
}

// broke ends the change after a panic.
func (c *change) broke(p any) {
	c.end(errResult(scrubText(fmt.Sprintf("internal error in %s: %v", c.rec.Tool, p))))
}

// stage plans the change, or ends it.
func (c *change) stage() {
	c.plan, c.targets, c.res, c.unplanned, c.failed = nil, nil, nil, false, false
	c.rec.Decision, c.rec.Outcome, c.rec.Reason = DecisionNA, "", ""
	c.safely(func() {
		p, err := c.prepare(c.ctx)
		if err == nil {
			c.targets = p.targets
		}
		var bad errPlan
		switch {
		case c.ctx.Err() != nil:
			c.end(c.r.canceled(c.rec))
		case err != nil:
			c.unplanned = errors.As(err, &bad)
			c.end(c.r.refuse(c.ctx, c.rec, err.Error()))
		case p.noop != "":
			agent.Report(c.ctx, agent.ToolDone, "no change")
			c.rec.Outcome = OutcomeOK
			c.end(c.r.result(p.noop))
		default:
			c.plan = p
		}
	})
}

// do makes the change. It returns false if it did not work.
func (c *change) do() bool {
	c.safely(func() {
		if c.ctx.Err() != nil {
			c.end(c.r.canceled(c.rec))
			return
		}
		if err := c.check(); err != nil {
			c.end(c.r.refuse(c.ctx, c.rec, err.Error()))
			return
		}
		agent.Report(c.ctx, agent.ToolRunning, "")
		c.started = true
		c.end(c.run(c.ctx, c.plan))
	})

	return !c.bad()
}

// bad tells whether the change ended and did not work.
func (c *change) bad() bool { return c.res.IsError || c.failed }

// skip ends a change that will not be made, approved or not.
func (c *change) skip(reason string) {
	c.rec.Outcome, c.rec.Reason = OutcomeSkipped, reason
	c.end(errResult("not run: " + reason))
}

// skipIfStopped skips the change if an earlier one to its cluster failed.
func (c *change) skipIfStopped(failed map[string]bool) bool {
	if c.external || !failed[c.lane()] {
		return false
	}
	c.skip("an earlier change to the same cluster failed")
	agent.Report(c.ctx, agent.ToolRefused, firstLine(c.res.Text))

	return true
}

// lane is what a failure stops: the later changes to the same cluster.
func (c *change) lane() string {
	if c.external {
		return "server " + c.rec.Object
	}

	return "cluster " + c.cluster
}

// staged is a call that holds one change, or a set of them.
type staged struct {
	ctx     context.Context
	callID  string
	changes []*change
	// plan plans the changes, again if need be.
	plan func()
	// result puts the outcomes of the changes into the result of the call.
	result func() agent.ToolResult
}

// Staged implements agent.Staged.
func (*staged) Staged() {}

// live are the changes that wait for a decision.
func (s *staged) live() []*change {
	var out []*change
	for _, c := range s.changes {
		if c.res == nil {
			out = append(out, c)
		}
	}

	return out
}

func single(ctx context.Context, callID string, c *change) *staged {
	s := &staged{ctx: ctx, callID: callID, changes: []*change{c}, plan: c.stage}
	s.result = func() agent.ToolResult { return *c.res }
	s.plan()

	return s
}

// Stages implements agent.Stager.
func (r *Registry) Stages(c agent.ToolCall) bool {
	t, ok := r.byName[c.Name]

	return ok && t.mutating
}

// Stage implements agent.Stager.
func (r *Registry) Stage(ctx context.Context, c agent.ToolCall) agent.Staged { return r.stage(ctx, c) }

func (r *Registry) stage(ctx context.Context, c agent.ToolCall) (s *staged) {
	defer func() {
		if p := recover(); p != nil {
			mode, since := r.asked()
			bad := &change{ctx: ctx, r: r, start: r.o.Now(), mode: mode, since: since, rec: &Record{
				At: r.o.Now(), Source: r.sourceName(), Session: r.session, Tool: c.Name, Decision: DecisionNA, ArgsDigest: digest(c.Args), Mutating: true,
			}}
			bad.broke(p)
			s = &staged{ctx: ctx, callID: c.ID, changes: []*change{bad}, plan: func() {}, result: func() agent.ToolResult { return *bad.res }}
		}
	}()
	t := r.byName[c.Name]
	if t.batch {
		return r.stageSet(ctx, t, c)
	}

	return single(ctx, c.ID, r.newChange(ctx, t, c))
}

func (r *Registry) newRecord(c agent.ToolCall) *Record {
	act := r.Describe(c)

	return &Record{
		At: r.o.Now(), Source: r.sourceName(), Session: r.session, Tool: c.Name, Decision: DecisionNA, ArgsDigest: digest(c.Args),
		Verb: act.Verb, Object: r.audited(c, &act), Cluster: act.Cluster, Mutating: act.Mutating,
	}
}

// newChange is the change of a call to a write tool.
func (r *Registry) newChange(ctx context.Context, t *tool, call agent.ToolCall) *change {
	mode, since := r.asked()
	act := r.Describe(call)
	c := &change{ctx: ctx, r: r, start: r.o.Now(), rec: r.newRecord(call), cluster: act.Cluster, object: act.Object, mode: mode, since: since}
	cc := &callCtx{ctx: ctx, r: r}
	c.prepare = func(ctx context.Context) (*plan, error) {
		if err := validate(t.compiled, call.Args); err != nil {
			return nil, err
		}
		// What was asked for may hold a Secret: only the plan keeps what it sends.
		defer func() { cc.a = args{} }()
		cc.a = args{}
		if err := json.Unmarshal(call.Args, &cc.a); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		sess, notes, err := r.resolve(cc.a.Cluster, true)
		if err != nil {
			return nil, err
		}
		cc.sess, cc.notes = sess, notes
		c.cluster, c.rec.Cluster = sess.Context(), sess.Context()
		if denied := r.guard(t, c.cluster); denied != nil {
			return nil, denied
		}
		if n, capped := r.left(); capped && n < 1 {
			return nil, r.overBudget()
		}
		pctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
		cc.ctx = pctx
		p, err := t.plan(cc)
		if err != nil {
			return nil, errPlan{errors.New(scrubText(fmt.Sprintf("cluster %q: nothing was changed: %v", c.cluster, err)))}
		}
		// Which of several resources a name was taken for is shown before it is approved.
		p.summary = withNotes(p.summary, "; ", cc.notes)

		return p, nil
	}
	c.check = func() error {
		sess, _, err := r.resolve(c.cluster, true)
		if err != nil {
			return err
		}
		if sess != cc.sess {
			return fmt.Errorf("cluster %q was connected again since the change was planned: nothing was changed", c.cluster)
		}
		if err := r.guard(t, c.cluster); err != nil {
			return err
		}
		if !r.spend() {
			return r.overBudget()
		}

		return nil
	}
	c.run = func(ctx context.Context, p *plan) agent.ToolResult {
		timeout := p.timeout
		if timeout == 0 {
			timeout = DefaultTimeout
		}
		rctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		text, err := p.run(rctx)
		var ran failedRun
		if errors.As(err, &ran) {
			c.failed, text, err = true, ran.text, nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return r.canceled(c.rec)
			}

			return errResult(scrubText(fmt.Sprintf("cluster %q: %v", c.cluster, err)))
		}
		agent.Report(ctx, agent.ToolDone, firstLine(text))
		c.rec.Outcome = OutcomeOK
		text = withNotes(text, "\nnote: ", cc.notes)

		return r.result(text)
	}

	return c
}

// Settle decides on staged calls with as few questions as can be, runs what was
// approved, in order, and returns the result of each call.
//
// That is one question, unless a call is about an object that an earlier one
// changes, or could not be planned before the earlier ones ran: such calls are
// planned again afterwards, so that what is shown is what will happen.
func (r *Registry) Settle(calls []agent.Staged) []agent.ToolResult {
	all := make([]*staged, 0, len(calls))
	for _, c := range calls {
		all = append(all, c.(*staged))
	}
	askedTogether(all)
	failed := map[string]bool{}
	for rest := all; len(rest) > 0; {
		now, later := split(rest)
		denied := r.settle(now, failed)
		for _, s := range later {
			if denied {
				s.drop("the changes before it were denied")
				continue
			}
			s.plan()
		}
		rest = later
	}
	out := make([]agent.ToolResult, 0, len(all))
	for _, s := range all {
		res := s.result()
		res.CallID = s.callID
		out = append(out, res)
	}

	return out
}

// askedTogether makes the calls of a step count from the first one. They were
// asked for at once, and each was planned after the one before it.
func askedTogether(all []*staged) {
	var cc []*change
	for _, s := range all {
		cc = append(cc, s.changes...)
	}
	for _, c := range cc {
		cc[0].since = min(cc[0].since, c.since)
	}
	for _, c := range cc {
		c.since = cc[0].since
	}
}

// drop ends the changes of a call that will not be asked about.
func (s *staged) drop(reason string) {
	for _, c := range s.live() {
		c.skip(reason)
	}
	agent.Report(s.ctx, agent.ToolRefused, "not run: "+reason)
}

// split tells the calls that can be decided on together from those that must
// be planned again once these ran. A call that is held back holds back all that
// comes after it on its clusters: nothing may overtake it there.
func split(ss []*staged) (now, later []*staged) {
	seen, held := map[string]bool{}, map[string]bool{}
	var live bool
	for _, s := range ss {
		var wait bool
		for _, c := range s.changes {
			wait = wait || c.unplanned || c.clashes(seen) || held[c.lane()]
		}
		if live && wait {
			later = append(later, s)
			for _, c := range s.changes {
				held[c.lane()] = true
			}
			continue
		}
		now = append(now, s)
		for _, c := range s.live() {
			live = true
			c.claim(seen)
		}
	}

	return now, later
}

func (c *change) clashes(seen map[string]bool) bool {
	for _, t := range c.targets {
		if seen[c.cluster+"/"+t] {
			return true
		}
	}

	return false
}

func (c *change) claim(seen map[string]bool) {
	for _, t := range c.targets {
		seen[c.cluster+"/"+t] = true
	}
}

// affordable returns the changes that the budget has room for, and their calls.
// The others end here.
func (r *Registry) affordable(ss []*staged) (live []*change, asking []*staged) {
	left, capped := r.left()
	for _, s := range ss {
		cc := s.live()
		// Tools that only read may ask too: they are not changes.
		n := 0
		for _, c := range cc {
			if c.rec.Mutating {
				n++
			}
		}
		if capped && n > 0 && n > left {
			for _, c := range cc {
				c.end(r.refuse(c.ctx, c.rec, fmt.Sprintf("the budget of %d changes for this session has no room for this: nothing was changed", r.o.MaxWrites)))
			}
			continue
		}
		left -= n
		if len(cc) > 0 {
			live, asking = append(live, cc...), append(asking, s)
		}
	}

	return live, asking
}

// settle decides on calls with one question, and runs them. failed remembers
// the clusters where a change failed. It returns whether the user said no.
func (r *Registry) settle(ss []*staged, failed map[string]bool) (denied bool) {
	defer func() {
		// A panic while deciding approves nothing: what did not run by now ends here.
		if p := recover(); p != nil {
			for _, s := range ss {
				for _, c := range s.live() {
					c.broke(p)
				}
				agent.Report(s.ctx, agent.ToolFailed, "internal error")
			}
		}
		for _, s := range ss {
			for _, c := range s.changes {
				c.record()
			}
		}
	}()
	// What is known not to run is not asked about.
	for _, s := range ss {
		for _, c := range s.live() {
			c.skipIfStopped(failed)
		}
	}
	live, asking := r.affordable(ss)
	if len(live) == 0 {
		return false
	}
	report := func(st agent.ToolStatus, note string) {
		for _, s := range asking {
			agent.Report(s.ctx, st, note)
		}
	}

	d := r.decide(live[0].ctx, live, report)
	for _, c := range live {
		c.rec.Decision, c.rec.DecidedBy, c.rec.Mode, c.rec.Reason, c.rec.Gatekeeper = d.decision, d.by, d.mode, d.reason, d.gate
	}
	switch {
	case d.canceled:
		for _, c := range live {
			c.rec.Decision = DecisionNA
			c.end(r.canceled(c.rec))
		}
		return false
	case d.refusal != "":
		for _, c := range live {
			c.end(r.refuse(c.ctx, c.rec, d.refusal))
		}
		report(agent.ToolRefused, firstLine(d.refusal))
		return true
	case !d.ok:
		for _, c := range live {
			c.rec.Outcome = OutcomeDenied
			c.end(errResult(c.deniedText()))
		}
		report(agent.ToolDenied, "denied by the user")
		return true
	}

	report(agent.ToolRunning, "")
	for _, c := range live {
		if c.skipIfStopped(failed) {
			c.record()
			continue
		}
		if !c.do() {
			failed[c.lane()] = true
		}
		// Now, not at the end of the set: bosun may be closed before that.
		c.record()
	}

	return false
}

func (c *change) deniedText() string {
	if c.external {
		return "the user denied this call. Nothing was run."
	}

	return "the user denied this change. Nothing was changed."
}

// withNotes ends s with each note, each after sep.
func withNotes(s, sep string, notes []string) string {
	for _, n := range notes {
		s += sep + n
	}

	return s
}
