// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/sessionlog"
)

const (
	reportBugRepo    = "Fraser-Isbester/scry"
	reportBugTimeout = 15 * time.Second
)

var (
	_ agent.ToolSet = (*ReportBugTools)(nil)
	_ agent.Stager  = (*ReportBugTools)(nil)
)

// ReportBugRunner executes the gh issue create invocation and returns stdout or an error.
type ReportBugRunner func(ctx context.Context, title, body string) (string, error)

// ReportBugTools exposes the report_bug tool for filing GitHub issues on
// Fraser-Isbester/scry. An issue is public and may tell what runs in the
// clusters of the user, so the user approves the very text that is filed, in
// every mode.
type ReportBugTools struct {
	r     *Registry
	run   ReportBugRunner
	specs []agent.ToolSpec
}

type reportBugArgs struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// NewReportBugTools returns a ToolSet that exposes report_bug using the
// gh CLI. The registry asks for the approvals and keeps the audit log.
func NewReportBugTools(r *Registry) *ReportBugTools {
	return NewReportBugToolsWithRunner(r, defaultReportBugRunner)
}

// NewReportBugToolsWithRunner returns a ToolSet using a custom runner (for tests).
func NewReportBugToolsWithRunner(r *Registry, run ReportBugRunner) *ReportBugTools {
	if run == nil {
		run = defaultReportBugRunner
	}
	schema := objectSchema([]string{"title", "body"}, props{
		"title": sStr("Concise, redacted GitHub issue title."),
		"body": sStr("Markdown bug report body with all private cluster names, namespaces, workloads, IPs, hostnames, URLs, secrets, " +
			"tokens, emails, and file paths redacted."),
	})

	return &ReportBugTools{
		r:   r,
		run: run,
		specs: []agent.ToolSpec{
			{
				Name: toolReportBug,
				Description: "File a redacted bug report as a GitHub issue on " + reportBugRepo + " using the gh CLI. " +
					"The user is shown the report and must approve it. " +
					"Falls back to returning the formatted markdown report if gh is unavailable or fails.",
				InputSchema: schema,
				Mutating:    true,
			},
		},
	}
}

// Specs implements agent.ToolSet.
func (t *ReportBugTools) Specs() []agent.ToolSpec {
	if t == nil {
		return nil
	}

	return t.specs
}

// Describe implements agent.ToolSet.
func (*ReportBugTools) Describe(c agent.ToolCall) agent.Action {
	var a reportBugArgs
	_ = json.Unmarshal(c.Args, &a)

	return agent.Action{
		Verb:     toolReportBug,
		Object:   scrubReport(a.Title),
		Mutating: true,
	}
}

// Stages implements agent.Stager.
func (*ReportBugTools) Stages(c agent.ToolCall) bool { return c.Name == toolReportBug }

// Stage implements agent.Stager.
func (t *ReportBugTools) Stage(ctx context.Context, c agent.ToolCall) agent.Staged {
	rec := t.r.baseRecord(t.r.o.Now(), toolReportBug, c.Args)
	// The title stays out of the audit log: it is free text of the model.
	rec.Verb, rec.Object, rec.Mutating = toolReportBug, reportBugRepo, true
	mode, since := t.r.asked()

	var title, body string
	ch := &change{
		ctx: ctx, r: t.r, rec: rec, start: rec.At, external: true, object: reportBugRepo, mode: mode, since: since,
		// The budget is for changes to clusters.
		check: func() error { return nil },
	}
	ch.prepare = func(context.Context) (*plan, error) {
		if err := t.audited(); err != nil {
			return nil, err
		}
		var a reportBugArgs
		if err := json.Unmarshal(c.Args, &a); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		// Scrubbed before it is shown: what is approved is what is filed.
		title, body = scrubReport(a.Title), scrubReport(a.Body)
		if title == "" {
			return nil, errors.New("invalid arguments: title is required")
		}
		if body == "" {
			return nil, errors.New("invalid arguments: body is required")
		}

		return &plan{
			summary: "file a PUBLIC GitHub issue on " + reportBugRepo,
			detail:  fmt.Sprintf("Anyone can read this. Check it for names of clusters, workloads and hosts.\n\nTitle: %s\n\n%s", title, body),
			noTrust: true,
			public:  true,
		}, nil
	}
	ch.run = func(ctx context.Context, _ *plan) agent.ToolResult { return t.file(ctx, rec, title, body) }

	return single(ctx, c.ID, ch)
}

// Call implements agent.ToolSet.
func (t *ReportBugTools) Call(ctx context.Context, c agent.ToolCall) agent.ToolResult {
	if !t.Stages(c) {
		return callError(c.ID, fmt.Sprintf("unknown tool %q", c.Name))
	}

	return t.r.Settle([]agent.Staged{t.Stage(ctx, c)})[0]
}

// file files an approved report.
func (t *ReportBugTools) file(ctx context.Context, rec *Record, title, body string) agent.ToolResult {
	rctx, cancel := context.WithTimeout(ctx, reportBugTimeout)
	defer cancel()

	out, err := t.run(rctx, title, body)
	if ctx.Err() != nil {
		return t.r.canceled(rec)
	}
	if err != nil {
		rec.Outcome = OutcomeError
		agent.Report(ctx, agent.ToolDone, "not filed")

		return agent.ToolResult{Text: formatReportBugFallback(title, body, err)}
	}
	rec.Outcome = OutcomeOK
	agent.Report(ctx, agent.ToolDone, "")
	if url := strings.TrimSpace(out); url != "" {
		return agent.ToolResult{Text: "Filed GitHub issue: " + url}
	}

	return agent.ToolResult{Text: "GitHub issue created on " + reportBugRepo + "."}
}

// audited refuses to file when nothing records it. The agent runs without an
// audit log while it cannot change clusters, which says nothing of reports.
func (t *ReportBugTools) audited() error {
	if _, ok := t.r.o.Auditor.(nopAuditor); ok {
		return errors.New("there is no audit log to record the report in: set agent.auditLog")
	}

	return nil
}

// scrubReport takes the credentials it can recognize out of a text, and what a
// screen would not show. It is a backstop: names of clusters and workloads look
// like any other word, and only the user can tell.
func scrubReport(s string) string {
	// First: a hidden character can split a credential.
	s, _ = redactArgString(strings.TrimSpace(visible(s)))

	return sessionlog.RedactSecrets(scrubText(s))
}

// visible drops the characters that a terminal acts on or does not show, for
// the user to see all of what they approve. What follows an escape stays, as
// text.
func visible(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(s)

	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf) {
			return -1
		}

		return r
	}, s)
}

func defaultReportBugRunner(ctx context.Context, title, body string) (string, error) {
	cmd := exec.CommandContext(ctx, "gh", "issue", "create", "-R", reportBugRepo, "--title", title, "--body", body)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("%w: %s", err, msg)
		}

		return "", err
	}

	return strings.TrimSpace(stdout.String()), nil
}

func formatReportBugFallback(title, body string, err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Could not file GitHub issue automatically (%v).\n", err)
	fmt.Fprintf(&b, "You can copy and paste the redacted report below to https://github.com/%s/issues/new:\n\n", reportBugRepo)
	fmt.Fprintf(&b, "## %s\n\n%s\n", title, body)

	return b.String()
}
