// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fraser-isbester/bosun/internal/agent"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Confirmation policies of an external server.
const (
	ConfirmAlways = "always"
	ConfirmWrites = "writes"
)

// Guard wraps the tool set of an external server, whose tools are listed as
// server_tool. A call needs an approval first: always, or only for the tools that
// do not say they only read. Its result is scrubbed of credentials, capped and
// audited like those of the fleet tools. Nobody can trust an external tool
// for the session: each call asks again.
func (r *Registry) Guard(server, confirm string, set agent.ToolSet) agent.ToolSet {
	return &guarded{r: r, server: server, confirm: confirm, set: set}
}

type guarded struct {
	r       *Registry
	server  string
	confirm string
	set     agent.ToolSet
}

// Specs implements agent.ToolSet.
func (g *guarded) Specs() []agent.ToolSpec { return g.set.Specs() }

// Describe implements agent.ToolSet.
func (g *guarded) Describe(c agent.ToolCall) agent.Action {
	act := g.set.Describe(c)
	act.Object = g.server
	act.Mutating = act.Mutating || g.mutating(c.Name)

	return act
}

func (g *guarded) mutating(name string) bool {
	for _, sp := range g.set.Specs() {
		if sp.Name == name {
			return sp.Mutating
		}
	}

	return true
}

// asks tells whether a call needs an approval.
func (g *guarded) asks(name string) bool { return g.confirm == ConfirmAlways || g.mutating(name) }

// Stages implements agent.Stager.
func (g *guarded) Stages(c agent.ToolCall) bool { return g.asks(c.Name) }

// Stage implements agent.Stager. There is no dry run of an external tool: its
// arguments are what is approved.
func (g *guarded) Stage(ctx context.Context, c agent.ToolCall) agent.Staged {
	ch := g.newChange(ctx, c)
	ch.prepare = func(context.Context) (*plan, error) {
		detail, ask := argsText(c.Args)
		return &plan{
			summary: fmt.Sprintf("run %s of the server %s", c.Name, g.server),
			detail:  detail,
			noTrust: true,
			askUser: ask,
		}, nil
	}

	return single(ctx, c.ID, ch)
}

func (g *guarded) newChange(ctx context.Context, c agent.ToolCall) *change {
	r := g.r
	rec := &Record{
		At: r.o.Now(), Source: r.sourceName(), Session: r.session, Tool: g.server + "_" + c.Name, Verb: c.Name, Object: g.server,
		Mutating: g.mutating(c.Name), Decision: DecisionNA, ArgsDigest: digest(c.Args),
	}

	mode, since := r.asked()

	return &change{
		ctx: ctx, r: r, rec: rec, start: rec.At, external: true, object: g.server, mode: mode, since: since,
		check: func() error {
			if rec.Mutating && !r.spend() {
				return r.overBudget()
			}

			return nil
		},
		run: func(ctx context.Context, _ *plan) agent.ToolResult { return g.run(ctx, c, rec) },
	}
}

// Call implements agent.ToolSet.
func (g *guarded) Call(ctx context.Context, c agent.ToolCall) agent.ToolResult {
	if g.Stages(c) {
		return g.r.Settle([]agent.Staged{g.Stage(ctx, c)})[0]
	}
	ch := g.newChange(ctx, c)
	ch.do()
	res := *ch.res
	res.CallID = c.ID
	g.r.finish(ch.rec, &res, ch.start)

	return res
}

func (g *guarded) run(ctx context.Context, c agent.ToolCall, rec *Record) agent.ToolResult {
	res := g.set.Call(ctx, c)
	if ctx.Err() != nil {
		return g.r.canceled(rec)
	}
	failed := res.IsError
	res = g.r.result(res.Text)
	res.IsError = failed
	if failed {
		rec.Outcome = OutcomeError
	} else {
		rec.Outcome = OutcomeOK
		agent.Report(ctx, agent.ToolDone, "")
	}

	return res
}

// argsText shows the arguments of a call as the user should check them, redacting
// recognizable Secrets and credentials. It returns askUser=true when Secret
// content was redacted or the arguments could not be parsed as JSON so the user
// is asked directly rather than sending uncertain arguments to the gatekeeper.
func argsText(raw json.RawMessage) (string, bool) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return scrubText(string(raw)), true
	}
	redacted := redactExternalArgs(v)
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return scrubText(string(raw)), true
	}
	text := string(out)
	scrubbed := scrubText(text)
	if scrubbed != text {
		redacted = true
	}

	return scrubbed, redacted
}

func redactExternalArgs(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		redacted := false
		if k, ok := t["kind"].(string); ok && strings.EqualFold(strings.TrimSpace(k), kindSecret) {
			u := &unstructured.Unstructured{Object: t}
			redactSecret(u, false)
			redacted = true
		}
		for k, e := range t {
			if s, ok := e.(string); ok {
				switch {
				case holdsSecretManifest(s):
					t[k] = "<redacted: Secret manifest>"
					redacted = true
				case looksLikeKubeconfig(s):
					t[k] = fmt.Sprintf(redactedKubecfg, len(s))
					redacted = true
				case privateKey.MatchString(s):
					t[k] = privateKey.ReplaceAllString(s, "<redacted: private key>")
					redacted = true
				}
				continue
			}
			if redactExternalArgs(e) {
				redacted = true
			}
		}

		return redacted
	case []any:
		redacted := false
		for i, e := range t {
			if s, ok := e.(string); ok {
				switch {
				case holdsSecretManifest(s):
					t[i] = "<redacted: Secret manifest>"
					redacted = true
				case looksLikeKubeconfig(s):
					t[i] = fmt.Sprintf(redactedKubecfg, len(s))
					redacted = true
				case privateKey.MatchString(s):
					t[i] = privateKey.ReplaceAllString(s, "<redacted: private key>")
					redacted = true
				}
				continue
			}
			if redactExternalArgs(e) {
				redacted = true
			}
		}

		return redacted
	}

	return false
}
