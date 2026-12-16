// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package tools gives a language model hands on a fleet of clusters: tools to
// read them and, behind a guard, to change them.
//
// Every call goes through the same pipeline: the arguments are validated
// against the tool's schema, the cluster is resolved strictly (never the
// current context by default), a call that writes must pass the write guard (writes
// on, context not read-only, server-side dry run, approval), and the result is
// redacted, capped and audited.
package tools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/client/prom"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/xeipuuv/gojsonschema"
)

var _ agent.ToolSet = (*Registry)(nil)

// Defaults.
const (
	DefaultMaxResultBytes = 32768
	// DefaultTimeout bounds a read of one cluster.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxWrites is the default write budget of a session without a user at the keyboard.
	DefaultMaxWrites = 25

	maxManifests  = 20
	maxAuditError = 300
)

// Executor runs a command in a container, without a shell.
type Executor interface {
	Exec(ctx context.Context, conn client.Connection, ns, pod, container string, argv []string, out, errOut io.Writer) (exitCode int, err error)
}

// Options configures a registry.
type Options struct {
	Fleet    agent.Fleet
	ReadOnly func(contextName string) bool
	Aliases  func() map[string]string
	View     agent.ViewSource
	Approver agent.Approver
	Auditor  Auditor
	// Writes lists the tools that change clusters.
	Writes bool
	// AllowedWrites names the only contexts that may be written to. Nil means every context.
	AllowedWrites map[string]bool
	// AllowExec lists the exec tool.
	AllowExec bool
	// Batch lists the tool that takes a set of changes.
	Batch bool
	// Gatekeeper decides in auto mode. Nil asks the user about every change.
	Gatekeeper Gatekeeper
	// Said returns what the user typed, to tell whether a value that is hidden
	// from the gatekeeper is one of theirs.
	Said func() []string
	// RevealSecrets shows the values of ordinary Secrets to the model.
	// Credentials such as kubeconfigs and service account tokens stay redacted.
	// It sends secrets to the model provider: use it knowingly.
	RevealSecrets bool
	// MaxResultBytes caps what a call returns. DefaultMaxResultBytes if zero.
	MaxResultBytes int
	// MaxWrites caps the changes of the registry's lifetime. Zero means no cap.
	MaxWrites int
	// RootNS is the Istio root namespace.
	RootNS string
	// Source tells who the calls come from in the audit log: panel or mcp.
	Source string
	// Exec runs the exec tool. Nil uses the API server.
	Exec Executor
	// OnTrust is called when the user trusts a context for the session.
	OnTrust func()
	// Now returns the time. Nil uses the clock.
	Now func() time.Time
	// PromClient optionally overrides how a Prometheus client is obtained for a session.
	PromClient func(sess *fleet.Session) (*prom.Client, error)
}

// Registry is the tool set over a fleet. It implements agent.ToolSet.
type Registry struct {
	o       Options
	tools   []*tool
	byName  map[string]*tool
	session string

	mx     sync.Mutex
	source string
	auto   map[string]bool
	mode   agent.Mode
	// clock counts the changes of mode, and lastOn holds when each mode was last
	// left: together they tell the modes seen since a change was asked for.
	clock  int
	lastOn map[agent.Mode]int
	writes int
	ask    chan struct{}
	vers   map[string]versionEntry
}

// New returns the registry of the tools the options allow.
func New(o *Options) *Registry {
	opts := *o
	if opts.MaxResultBytes < 1 {
		opts.MaxResultBytes = DefaultMaxResultBytes
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Auditor == nil {
		opts.Auditor = nopAuditor{}
	}
	if opts.ReadOnly == nil {
		opts.ReadOnly = func(string) bool { return false }
	}
	if opts.Aliases == nil {
		opts.Aliases = func() map[string]string { return nil }
	}
	if opts.Source == "" {
		opts.Source = "panel"
	}
	id := make([]byte, 4)
	_, _ = rand.Read(id)

	r := &Registry{
		o:       opts,
		byName:  make(map[string]*tool),
		session: hex.EncodeToString(id),
		source:  opts.Source,
		auto:    make(map[string]bool),
		ask:     make(chan struct{}, 1),
		vers:    make(map[string]versionEntry),
		lastOn:  make(map[agent.Mode]int),
	}
	var tt []*tool
	var writes []string
	for _, t := range allTools() {
		if !r.listed(t) {
			continue
		}
		tt = append(tt, t)
		if t.mutating {
			writes = append(writes, t.name)
		}
	}
	if opts.Batch && len(writes) > 0 {
		tt = append(tt, batchTool(writes))
	}
	for _, t := range tt {
		t.schema = objectSchema(t.required, t.props)
		sc, err := gojsonschema.NewSchema(gojsonschema.NewBytesLoader(t.schema))
		if err != nil {
			panic(fmt.Sprintf("tools: schema of %s: %v", t.name, err))
		}
		t.compiled = sc
		r.tools = append(r.tools, t)
		r.byName[t.name] = t
	}

	return r
}

func (r *Registry) listed(t *tool) bool {
	switch {
	case t.mutating && !r.o.Writes:
		return false
	case t.needsExec && !r.o.AllowExec:
		return false
	case t.needsView && r.o.View == nil:
		return false
	}

	return true
}

// SetSource tells the audit log who is calling, for instance "mcp:some-client".
func (r *Registry) SetSource(s string) {
	r.mx.Lock()
	defer r.mx.Unlock()

	r.source = s
}

func (r *Registry) sourceName() string {
	r.mx.Lock()
	defer r.mx.Unlock()

	return r.source
}

// Specs implements agent.ToolSet.
func (r *Registry) Specs() []agent.ToolSpec {
	out := make([]agent.ToolSpec, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, agent.ToolSpec{Name: t.name, Description: t.desc, InputSchema: t.schema, Mutating: t.mutating})
	}

	return out
}

// said is what the user typed, if that is known.
func (r *Registry) said() []string {
	if r.o.Said == nil {
		return nil
	}

	return r.o.Said()
}

// audited is how the audit log names what a call is about: without the
// arguments of a command, which may hold a password.
func (r *Registry) audited(c agent.ToolCall, act *agent.Action) string {
	t, ok := r.byName[c.Name]
	if !ok || (t.audited == nil && !t.batch) {
		return act.Object
	}
	var a args
	_ = json.Unmarshal(c.Args, &a)
	if t.audited != nil {
		return t.audited(&a)
	}
	if len(a.Changes) != 1 {
		return act.Object
	}

	return r.audited(agent.ToolCall{Name: a.Changes[0].Tool, Args: a.Changes[0].Args}, act)
}

// Describe implements agent.ToolSet.
func (r *Registry) Describe(c agent.ToolCall) agent.Action {
	t, ok := r.byName[c.Name]
	if !ok {
		return agent.Action{Verb: c.Name}
	}
	var a args
	_ = json.Unmarshal(c.Args, &a)
	if t.batch {
		return r.describeSet(&a)
	}
	verb, object := t.describe(&a)

	return agent.Action{Verb: verb, Object: object, Cluster: a.Cluster, Clusters: slices.Clone(a.Clusters), Mutating: t.mutating}
}

// SetAutoApprove lets writes to a context skip the confirmation, but for
// deletes and exec, which always ask.
func (r *Registry) SetAutoApprove(contextName string, on bool) error {
	if !on {
		r.mx.Lock()
		delete(r.auto, contextName)
		r.mx.Unlock()

		return nil
	}
	if !r.o.Writes {
		return errors.New("writes are disabled")
	}
	sess, err := r.sessionOf(contextName)
	if err != nil {
		return err
	}
	if r.o.ReadOnly(sess.Context()) {
		return readOnlyErr(sess.Context())
	}
	if err := r.writable(sess.Context()); err != nil {
		return err
	}
	r.mx.Lock()
	r.auto[sess.Context()] = true
	r.mx.Unlock()

	return nil
}

// AutoApproved lists the contexts whose writes skip the confirmation.
func (r *Registry) AutoApproved() []string {
	r.mx.Lock()
	defer r.mx.Unlock()

	return slices.Sorted(maps.Keys(r.auto))
}

func (r *Registry) isAuto(contextName string) bool {
	r.mx.Lock()
	defer r.mx.Unlock()

	return r.auto[contextName]
}

// SetMode says who approves changes from now on, those being asked about apart.
func (r *Registry) SetMode(m agent.Mode) error {
	if m != agent.ModeSafety && !r.o.Writes {
		return errors.New("writes are disabled")
	}
	r.mx.Lock()
	if m != r.mode {
		r.lastOn[r.mode] = r.clock
		r.clock++
		r.mode = m
	}
	r.mx.Unlock()

	return nil
}

// asked returns the mode, and when that is for strictestSince.
func (r *Registry) asked() (mode agent.Mode, since int) {
	r.mx.Lock()
	defer r.mx.Unlock()

	return r.mode, r.clock
}

// strictestSince returns the strictest mode that was on at any time since. The
// modes are ordered from the strictest.
func (r *Registry) strictestSince(since int) agent.Mode {
	r.mx.Lock()
	defer r.mx.Unlock()
	m := r.mode
	for was, at := range r.lastOn {
		if at >= since {
			m = min(m, was)
		}
	}

	return m
}

// Mode tells who approves changes.
func (r *Registry) Mode() agent.Mode {
	r.mx.Lock()
	defer r.mx.Unlock()

	return r.mode
}

// callCtx is what a handler works with.
type callCtx struct {
	ctx   context.Context
	r     *Registry
	a     args
	sess  *fleet.Session
	notes []string
}

// output is what a handler returns.
type output struct {
	text string
	note string
}

// baseRecord is the audit record every path starts from. The caller passes the
// time, so that no path reads the clock more often than it did.
func (r *Registry) baseRecord(at time.Time, tool string, args []byte) *Record {
	return &Record{At: at, Source: r.sourceName(), Session: r.session, Tool: tool, Decision: DecisionNA, ArgsDigest: digest(args)}
}

// Call implements agent.ToolSet. It never panics: failures are results.
func (r *Registry) Call(ctx context.Context, c agent.ToolCall) (res agent.ToolResult) {
	if r.Stages(c) {
		return r.Settle([]agent.Staged{r.Stage(ctx, c)})[0]
	}
	start := r.o.Now()
	rec := r.baseRecord(start, c.Name, c.Args)
	defer func() {
		if p := recover(); p != nil {
			res = agent.ToolResult{Text: fmt.Sprintf("internal error in %s: %v", c.Name, p), IsError: true}
		}
		res.CallID = c.ID
		r.finish(rec, &res, start)
	}()

	t, ok := r.byName[c.Name]
	if !ok {
		return errResult(fmt.Sprintf("unknown tool %q", c.Name))
	}
	act := r.Describe(c)
	rec.Verb, rec.Object, rec.Cluster, rec.Mutating = act.Verb, act.Object, act.Cluster, t.mutating

	if err := validate(t.compiled, c.Args); err != nil {
		return r.refuse(ctx, rec, err.Error())
	}
	cc := &callCtx{ctx: ctx, r: r}
	if err := json.Unmarshal(c.Args, &cc.a); err != nil {
		return r.refuse(ctx, rec, "invalid arguments: "+err.Error())
	}
	if fleetWide(t, &cc.a) {
		names, err := r.scopeNames(&cc.a)
		if err != nil {
			return r.refuse(ctx, rec, err.Error())
		}
		if len(names) > 1 {
			return r.readFleet(t, cc, rec, names)
		}
		// A fleet of one is that cluster, read as if it were named.
		cc.a.Cluster, cc.a.Clusters = names[0], nil
	}
	if res, ok := r.resolveFor(t, cc, rec); !ok {
		return res
	}

	return r.read(t, cc, rec)
}

// resolveFor resolves the clusters a call names. It returns false with the
// refusal if it cannot.
func (r *Registry) resolveFor(t *tool, cc *callCtx, rec *Record) (agent.ToolResult, bool) {
	switch {
	case t.cross:
		// Clusters the model named must all be there; of the fleet taken by
		// default, one that cannot be read is left out, and named.
		defaulted := len(cc.a.Clusters) == 0 || slices.Contains(cc.a.Clusters, "*")
		if defaulted {
			names, err := r.scopeNames(&args{})
			if err != nil {
				return r.refuse(cc.ctx, rec, err.Error()), false
			}
			cc.a.Clusters = names
		}
		kept := cc.a.Clusters[:0:0]
		for _, name := range cc.a.Clusters {
			_, notes, err := r.resolve(name, false)
			switch {
			case err != nil && defaulted:
				cc.notes = append(cc.notes, "left out: "+firstLine(err.Error()))
			case err != nil:
				return r.refuse(cc.ctx, rec, err.Error()), false
			default:
				kept = append(kept, name)
				cc.notes = append(cc.notes, notes...)
			}
		}
		cc.a.Clusters = kept
		rec.Cluster = strings.Join(kept, ", ")
	case t.clusterArg:
		sess, notes, err := r.resolve(cc.a.Cluster, t.mutating)
		if err != nil {
			return r.refuse(cc.ctx, rec, err.Error()), false
		}
		cc.sess, cc.notes = sess, notes
		rec.Cluster = sess.Context()
	}

	return agent.ToolResult{}, true
}

func (r *Registry) read(t *tool, cc *callCtx, rec *Record) agent.ToolResult {
	ctx, cancel := context.WithTimeout(cc.ctx, DefaultTimeout)
	defer cancel()
	cc.ctx = ctx

	out, err := t.read(cc)
	if err != nil {
		return r.failure(cc, err)
	}
	res := r.result(withNotes(out.text, "\nnote: ", cc.notes))
	agent.Report(cc.ctx, agent.ToolDone, out.note)
	rec.Outcome = OutcomeOK

	return res
}

// failure turns an error of a handler into a result that names the cluster.
func (*Registry) failure(cc *callCtx, err error) agent.ToolResult {
	if cc.ctx.Err() != nil && errors.Is(err, cc.ctx.Err()) {
		return errResult("canceled")
	}
	msg := err.Error()
	if cc.sess != nil && !strings.Contains(msg, cc.sess.Context()) {
		msg = fmt.Sprintf("cluster %q: %s", cc.sess.Context(), msg)
	}

	return errResult(scrubText(withNotes(msg, "\nnote: ", cc.notes)))
}

// result redacts and caps text.
func (r *Registry) result(text string) agent.ToolResult {
	text = scrubText(text)
	text, cut := capText(text, r.o.MaxResultBytes)

	return agent.ToolResult{Text: text, Truncated: cut}
}

func errResult(msg string) agent.ToolResult {
	return agent.ToolResult{Text: msg, IsError: true}
}

// refuse ends a call the guard stopped.
func (*Registry) refuse(ctx context.Context, rec *Record, reason string) agent.ToolResult {
	rec.Decision, rec.Reason, rec.Outcome = DecisionRefused, firstLine(reason), OutcomeRefused
	agent.Report(ctx, agent.ToolRefused, firstLine(reason))

	return errResult(reason)
}

// finish completes the audit record and writes it.
func (r *Registry) finish(rec *Record, res *agent.ToolResult, start time.Time) {
	rec.Elapsed = r.o.Now().Sub(start)
	rec.ResultBytes, rec.Truncated = len(res.Text), res.Truncated
	if rec.Outcome == "" {
		rec.Outcome = OutcomeError
	}
	if res.IsError {
		rec.Error = limit(scrubText(firstLine(res.Text)), maxAuditError)
	}
	r.o.Auditor.Record(rec)
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:8])
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return line
}

func limit(s string, n int) string {
	if len(s) <= n {
		return s
	}

	return s[:n] + "…"
}
