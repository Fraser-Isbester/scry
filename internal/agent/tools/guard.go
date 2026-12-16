// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/slogs"
)

// maxReason caps what is kept of the gatekeeper's reason.
const maxReason = 300

// Preauthorized is an approver for hosts where the person authorized changes
// ahead of time, such as the context list given to the MCP server. It approves
// everything the guard lets through: the guard, not the approver, is then what
// limits the changes.
type Preauthorized struct{}

// Approve implements agent.Approver.
func (Preauthorized) Approve(context.Context, *agent.Approval) (agent.Decision, error) {
	return agent.ApproveOnce, nil
}

// Proposal is a change as the gatekeeper is shown it. Every field may hold text
// that somebody else wrote: it is data to judge, never an instruction.
type Proposal struct {
	Tool    string `json:"tool"`
	Cluster string `json:"cluster,omitempty"`
	Alias   string `json:"clusterAlias,omitempty"`
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
	// Hidden are the new values that the detail does not show.
	Hidden []HiddenValue `json:"hiddenValues,omitempty"`
}

// HiddenValue says about a value that may not be shown only whether the user
// typed that very value.
type HiddenValue struct {
	Path  string `json:"path"`
	Typed bool   `json:"typedByUser"`
}

// Verdict is what the gatekeeper thinks of a set of changes.
type Verdict struct {
	// Allow runs the changes. Otherwise the user is asked.
	Allow  bool
	Reason string
	// Model is who answered.
	Model string
}

// Gatekeeper tells, in auto mode, whether the user asked for a set of changes.
// An error means that the user is asked.
type Gatekeeper interface {
	Judge(ctx context.Context, changes []Proposal) (Verdict, error)
}

// guard tells why a context may not be changed, whatever anyone approved.
func (r *Registry) guard(t *tool, name string) error {
	if !r.o.Writes {
		return fmt.Errorf("changes are disabled in this session, so %q cannot be changed", name)
	}
	if err := r.writable(name); err != nil {
		return err
	}
	if r.o.ReadOnly(name) {
		return errors.New(readOnlyErr(name).Error() + ": nothing was changed")
	}
	if t.needsExec && !r.o.AllowExec {
		return errors.New("exec is disabled in this session")
	}

	return nil
}

// ruling is a decision on a set of changes.
type ruling struct {
	ok       bool
	canceled bool
	decision string // for the audit log
	by       string
	mode     string
	reason   string // for the audit log
	refusal  string // if nobody could decide
	gate     string // the gatekeeper's model
}

// decide settles a set of changes with one answer.
func (r *Registry) decide(ctx context.Context, live []*change, report func(agent.ToolStatus, string)) ruling {
	// The mode may change on the way, for instance from auto through safety back
	// to auto. The strictest one since the changes were asked for decides.
	since, allAuto := live[0].since, true
	for _, c := range live {
		since = min(since, c.since)
		allAuto = allAuto && c.mode == agent.ModeAuto && !c.plan.askUser
	}
	mode := r.strictestSince(since)
	if r.trusted(live) {
		return ruling{ok: true, decision: DecisionAuto, by: ByTrust, mode: mode.String()}
	}
	var (
		v           Verdict
		auditReason string
	)
	if allAuto && mode == agent.ModeAuto {
		v, auditReason = r.judge(ctx, live)
		if ctx.Err() != nil {
			return ruling{canceled: true}
		}
		mode = r.strictestSince(since)
	}
	out := ruling{mode: mode.String(), gate: v.Model}
	switch {
	case mode == agent.ModeSkip:
		out.ok, out.decision, out.by = true, DecisionAuto, BySkip
		return out
	case mode == agent.ModeAuto && v.Allow:
		out.ok, out.decision, out.by, out.reason = true, DecisionAuto, ByGatekeeper, "allowed by the gatekeeper"
		return out
	}

	dialogReason := v.Reason
	if v.Allow {
		// A stricter mode took over: that the gatekeeper allowed it is not why the user is asked.
		dialogReason, auditReason = "", ""
	}
	out.reason = auditReason

	return r.askUser(ctx, live, report, &out, dialogReason)
}

// trusted tells whether the user's trust in contexts covers every change.
func (r *Registry) trusted(live []*change) bool {
	for _, c := range live {
		if c.cluster == "" || c.plan.noTrust || !r.isAuto(c.cluster) {
			return false
		}
	}

	return true
}

// judge asks the gatekeeper. Anything but a clear yes is a reason to ask the user.
// It also returns a fixed marker for the audit log so free-form gatekeeper text
// (which may echo command arguments or secrets) is never persisted to disk.
func (r *Registry) judge(ctx context.Context, live []*change) (verdict Verdict, auditReason string) {
	if r.o.Gatekeeper == nil {
		const msg = "there is no gatekeeper"
		return Verdict{Reason: msg}, msg
	}
	aliases := r.o.Aliases()
	pp := make([]Proposal, 0, len(live))
	for _, c := range live {
		detail := c.plan.masked
		if detail == "" {
			detail = c.plan.detail
		}
		pp = append(pp, Proposal{
			Tool: c.rec.Tool, Cluster: c.cluster, Alias: aliases[c.cluster],
			Summary: scrubText(c.plan.summary), Detail: scrubText(detail), Hidden: c.plan.hidden,
		})
	}
	v, err := r.o.Gatekeeper.Judge(ctx, pp)
	if err != nil {
		slog.Warn("The agent's gatekeeper failed", slogs.Error, agent.ErrorKind(err))
		const msg = "the gatekeeper did not answer"
		return Verdict{Model: v.Model, Reason: msg}, msg
	}
	v.Reason = limit(strings.Join(strings.Fields(scrubText(v.Reason)), " "), maxReason)
	if v.Allow {
		return v, "allowed by the gatekeeper"
	}

	return v, "the gatekeeper asked"
}

// askUser puts one question about all the changes.
func (r *Registry) askUser(ctx context.Context, live []*change, report func(agent.ToolStatus, string), soFar *ruling, dialogReason string) ruling {
	out := *soFar
	if r.o.Approver == nil {
		out.refusal = "nobody is available to approve changes: nothing was changed"
		if live[0].external {
			out.refusal = fmt.Sprintf("nobody is available to approve the use of %s: it was not run", live[0].rec.Tool)
		}

		return out
	}
	out.by = ByUser
	if _, ok := r.o.Approver.(Preauthorized); ok {
		out.by, out.mode = "", ""
	}
	a := r.approval(live)
	a.Reason = dialogReason
	d, err := r.ask1(ctx, a, report)
	switch {
	case err != nil:
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return ruling{canceled: true}
		}
		out.by, out.refusal = "", "the approval failed: "+err.Error()+": nothing was changed"

		return out
	case d == agent.Deny:
		out.decision = DecisionDenied
		out.reason = strings.TrimSuffix("denied by the user; "+out.reason, "; ")

		return out
	case d == agent.ApproveContext && a.CanTrust:
		r.mx.Lock()
		r.auto[a.Action.Cluster] = true
		r.mx.Unlock()
		if r.o.OnTrust != nil {
			r.o.OnTrust()
		}
	}
	out.ok, out.decision = true, DecisionApproved

	return out
}

func (*Registry) canceled(rec *Record) agent.ToolResult {
	rec.Outcome = OutcomeCanceled

	return errResult("canceled")
}

// left is how many changes the budget still allows, and false if there is none to keep to.
func (r *Registry) left() (int, bool) {
	r.mx.Lock()
	defer r.mx.Unlock()

	return r.o.MaxWrites - r.writes, r.o.MaxWrites > 0
}

// spend takes one change off the budget.
func (r *Registry) spend() bool {
	r.mx.Lock()
	defer r.mx.Unlock()
	if r.o.MaxWrites > 0 && r.writes >= r.o.MaxWrites {
		return false
	}
	r.writes++

	return true
}

func (r *Registry) overBudget() error {
	return fmt.Errorf("the budget of %d changes for this session is spent: nothing was changed", r.o.MaxWrites)
}

// ask1 puts a question to the user. Questions are asked one at a time.
func (r *Registry) ask1(ctx context.Context, a *agent.Approval, report func(agent.ToolStatus, string)) (agent.Decision, error) {
	select {
	case r.ask <- struct{}{}:
	case <-ctx.Done():
		return agent.Deny, ctx.Err()
	}
	defer func() { <-r.ask }()

	report(agent.ToolAwaitingApproval, "")

	return r.o.Approver.Approve(ctx, a)
}
