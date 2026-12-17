// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
)

const (
	reportBugRepo    = "Fraser-Isbester/bosun"
	reportBugTimeout = 15 * time.Second
)

var _ agent.ToolSet = (*ReportBugTools)(nil)

// ReportBugRunner executes the gh issue create invocation and returns stdout or an error.
type ReportBugRunner func(ctx context.Context, title, body string) (string, error)

// ReportBugTools exposes the report_bug tool for filing GitHub issues on Fraser-Isbester/bosun.
type ReportBugTools struct {
	run   ReportBugRunner
	specs []agent.ToolSpec
}

type reportBugArgs struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// NewReportBugTools returns a ToolSet that exposes report_bug using the gh CLI.
func NewReportBugTools() *ReportBugTools {
	return NewReportBugToolsWithRunner(defaultReportBugRunner)
}

// NewReportBugToolsWithRunner returns a ToolSet using a custom runner (for tests).
func NewReportBugToolsWithRunner(run ReportBugRunner) *ReportBugTools {
	if run == nil {
		run = defaultReportBugRunner
	}
	schema := objectSchema([]string{"title", "body"}, props{
		"title": sStr("Concise, redacted GitHub issue title."),
		"body":  sStr("Markdown bug report body with all private cluster names, namespaces, workloads, IPs, hostnames, URLs, secrets, tokens, emails, and file paths redacted."),
	})

	return &ReportBugTools{
		run: run,
		specs: []agent.ToolSpec{
			{
				Name: toolReportBug,
				Description: "File a redacted bug report as a GitHub issue on " + reportBugRepo + " using the gh CLI. " +
					"Falls back to returning the formatted markdown report if gh is unavailable or fails.",
				InputSchema: schema,
				Mutating:    false,
			},
		},
	}
}

// Specs implements agent.ToolSet.
func (r *ReportBugTools) Specs() []agent.ToolSpec {
	if r == nil {
		return nil
	}

	return r.specs
}

// Describe implements agent.ToolSet.
func (*ReportBugTools) Describe(c agent.ToolCall) agent.Action {
	var a reportBugArgs
	_ = json.Unmarshal(c.Args, &a)

	return agent.Action{
		Verb:   "report_bug",
		Object: strings.TrimSpace(a.Title),
	}
}

// Call implements agent.ToolSet.
func (r *ReportBugTools) Call(ctx context.Context, c agent.ToolCall) agent.ToolResult {
	if c.Name != toolReportBug {
		return callError(c.ID, fmt.Sprintf("unknown tool %q", c.Name))
	}
	var a reportBugArgs
	if len(c.Args) > 0 {
		if err := json.Unmarshal(c.Args, &a); err != nil {
			return callError(c.ID, fmt.Sprintf("invalid arguments: %v", err))
		}
	}
	title := strings.TrimSpace(a.Title)
	body := strings.TrimSpace(a.Body)
	if title == "" {
		return callError(c.ID, "invalid arguments: title is required")
	}
	if body == "" {
		return callError(c.ID, "invalid arguments: body is required")
	}

	rctx, cancel := context.WithTimeout(ctx, reportBugTimeout)
	defer cancel()

	out, err := r.run(rctx, title, body)
	if err != nil {
		return agent.ToolResult{
			CallID: c.ID,
			Text:   formatReportBugFallback(title, body, err),
		}
	}

	url := strings.TrimSpace(out)
	if url == "" {
		return agent.ToolResult{
			CallID: c.ID,
			Text:   "GitHub issue created on " + reportBugRepo + ".",
		}
	}

	return agent.ToolResult{
		CallID: c.ID,
		Text:   "Filed GitHub issue: " + url,
	}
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
