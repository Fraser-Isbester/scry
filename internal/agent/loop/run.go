// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/slogs"
)

const (
	canceledText         = "canceled by the user"
	maxParallelReadCalls = 8
)

// turn is a run of the loop for one user message.
type turn struct {
	c             *Conversation
	ctx           context.Context
	gen           int
	prov          agent.Provider
	maxTokens     int
	contextBudget int
	system        string
	// specs are the tools of the turn. One that a server adds meanwhile waits
	// for the next turn: the model's reasoning is bound to the list it was given.
	specs []agent.ToolSpec
	usage agent.Usage

	// text is the assistant entry being written, 0 when there is none.
	text int
	// tools maps the id of a call the model is writing to its entry.
	tools map[string]int
}

func (c *Conversation) run(ctx context.Context, gen int, text string) {
	c.mx.Lock()
	prov, maxTokens, budget := c.o.Provider, c.o.MaxTokens, c.o.ContextBudget
	c.mx.Unlock()

	sys := c.o.System
	if c.o.Context != nil {
		if block := c.o.Context(ctx); block != "" {
			if sys != "" {
				sys += "\n\n" + block
			} else {
				sys = block
			}
		}
	}
	t := &turn{
		c:             c,
		ctx:           ctx,
		gen:           gen,
		prov:          prov,
		maxTokens:     maxTokens,
		contextBudget: budget,
		system:        sys,
		specs:         c.o.Tools.Specs(),
		tools:         map[string]int{},
	}

	c.remember(gen, agent.Message{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: text}}})

	stop, err := t.steps()
	t.end(stop, err)
}

var secretTokenRe = regexp.MustCompile(`(?i)\b(?:sk-[A-Za-z0-9_-]{4,}|AIza[A-Za-z0-9_-]{8,}|ya29\.[A-Za-z0-9._-]+|Bearer\s+\S+)`)

func sanitizeError(err error) error {
	var pe *agent.ProviderError
	if errors.As(err, &pe) {
		clean := *pe
		clean.Type = secretTokenRe.ReplaceAllString(clean.Type, "<redacted>")
		clean.Message = secretTokenRe.ReplaceAllString(clean.Message, "<redacted>")

		return &clean
	}
	if secretTokenRe.MatchString(err.Error()) {
		return errors.New(secretTokenRe.ReplaceAllString(err.Error(), "<redacted>"))
	}

	return err
}

func (t *turn) end(stop agent.StopReason, err error) {
	if err != nil {
		slog.Warn("Agent turn failed", slogs.Provider, t.prov.Name(), slogs.Error, agent.ErrorKind(err))
		err = sanitizeError(err)
		if msg, ok := contextOverflowNotice(t.prov.Model(), err); ok {
			t.notice(agent.NoticeError, msg)
		} else {
			t.notice(agent.NoticeError, err.Error())
		}
		stop = agent.StopError
	}
	if stop == agent.StopCanceled {
		t.notice(agent.NoticeInfo, "stopped")
	}
	t.c.emit(t.gen, &agent.Event{Kind: agent.EventTurnEnded, Stop: stop, Err: err, Usage: t.usage})
	t.c.promotePendingModel()
}

// contextOverflowNotice turns a provider's context-window rejection into a clear
// message naming the model and what the user can do. Bosun never switches models
// on its own.
func contextOverflowNotice(model string, err error) (string, bool) {
	var pe *agent.ProviderError
	if !errors.As(err, &pe) {
		return "", false
	}
	if pe.Status != http.StatusBadRequest && pe.Status != http.StatusRequestEntityTooLarge {
		return "", false
	}
	low := strings.ToLower(pe.Type + " " + pe.Message)
	for _, needle := range []string{
		"context_length_exceeded",
		"maximum context length",
		"prompt is too long",
		"input is too long",
		"exceeds the maximum",
		"context window",
		"too many tokens",
		"token limit",
	} {
		if strings.Contains(low, needle) {
			return fmt.Sprintf("This conversation does not fit %s (%s). "+
				"Switch to a model with a larger context window (/model) or start a new chat (/new).", model, pe.Message), true
		}
	}

	return "", false
}

func (t *turn) notice(level agent.NoticeLevel, text string) {
	t.text = 0
	t.c.add(t.gen, &agent.Entry{Kind: agent.EntryNotice, Level: level, Text: text, At: time.Now()})
}

// steps runs requests until the model is done, the user cancels or the steps run out.
func (t *turn) steps() (agent.StopReason, error) {
	for range t.c.o.MaxSteps {
		msg, stop, err := t.request()
		if err != nil {
			if t.ctx.Err() != nil {
				return agent.StopCanceled, nil
			}
			return agent.StopError, err
		}
		calls := t.keep(&msg, stop)
		if stop != agent.StopToolUse || len(calls) == 0 {
			t.finish(stop)
			return stop, nil
		}
		if !t.runCalls(calls) {
			return agent.StopCanceled, nil
		}
	}
	t.notice(agent.NoticeWarn, fmt.Sprintf("Stopped after %d steps. Send a message to continue.", t.c.o.MaxSteps))

	return agent.StopMaxSteps, nil
}

// finish adds the notice a stop reason deserves.
func (t *turn) finish(stop agent.StopReason) {
	switch stop {
	case agent.StopMaxTokens:
		t.notice(agent.NoticeWarn, "The answer was cut off at the output token limit (maxTokens).")
	case agent.StopRefusal:
		t.notice(agent.NoticeWarn, "The model declined to answer.")
	case agent.StopEnd, agent.StopToolUse, agent.StopMaxSteps, agent.StopCanceled, agent.StopError:
	}
}

// request streams one response and returns it, with why it ended.
func (t *turn) request() (agent.Message, agent.StopReason, error) {
	c := t.c
	c.mx.Lock()
	hist := fit(c.history, fixedTokens(t.system, t.specs), t.contextBudget)
	c.mx.Unlock()

	s, err := t.prov.Stream(t.ctx, agent.Request{System: t.system, Messages: hist, Tools: t.specs, MaxTokens: t.maxTokens})
	if err != nil {
		return agent.Message{}, agent.StopError, err
	}
	defer func() { _ = s.Close() }()

	for {
		ev, err := s.Recv()
		if errors.Is(err, io.EOF) {
			err = errors.New("the model's response ended without a stop reason")
		}
		if err != nil {
			t.abandon(t.ctx.Err() != nil)
			return agent.Message{}, agent.StopError, err
		}
		switch ev.Kind {
		case agent.StreamText:
			t.write(ev.Text)
		case agent.StreamToolStart:
			t.startTool(&ev.Call)
		case agent.StreamDone:
			t.usage.InputTokens += ev.Usage.InputTokens
			t.usage.OutputTokens += ev.Usage.OutputTokens

			return ev.Message, ev.Stop, nil
		}
	}
}

// write appends streamed text to the assistant entry, opening one if needed.
func (t *turn) write(text string) {
	if text == "" {
		return
	}
	if t.text == 0 {
		t.text = t.c.add(t.gen, &agent.Entry{Kind: agent.EntryAssistant, At: time.Now()})
		if t.text == 0 {
			return
		}
	}
	t.c.emit(t.gen, &agent.Event{Kind: agent.EventTextAppended, EntryID: t.text, Text: text})
}

func (t *turn) startTool(call *agent.ToolCall) {
	t.text = 0
	id := t.c.add(t.gen, &agent.Entry{
		Kind: agent.EntryTool,
		Tool: &agent.ToolActivity{CallID: call.ID, Tool: call.Name, Action: t.c.o.Tools.Describe(*call), Status: agent.ToolPending},
		At:   time.Now(),
	})
	t.tools[call.ID] = id
}

// abandon ends the calls the model was still writing.
func (t *turn) abandon(canceled bool) {
	status, note := agent.ToolFailed, "the response was interrupted"
	if canceled {
		status, note = agent.ToolCanceled, ""
	}
	for callID, id := range t.tools {
		t.c.mutate(t.gen, id, func(e *agent.Entry) {
			if e.Tool.Status == agent.ToolPending {
				e.Tool.Status, e.Tool.Note = status, note
			}
		})
		delete(t.tools, callID)
	}
}

// keep records the response in the history and returns the calls to run. A
// response cut off at the token limit cannot be trusted with its calls: they
// are dropped, so the history stays valid.
func (t *turn) keep(msg *agent.Message, stop agent.StopReason) []agent.ToolCall {
	var calls []agent.ToolCall
	blocks := make([]agent.Block, 0, len(msg.Blocks))
	for i := range msg.Blocks {
		b := msg.Blocks[i]
		if b.Kind == agent.BlockToolUse {
			if stop != agent.StopToolUse {
				continue
			}
			calls = append(calls, b.Call)
		}
		blocks = append(blocks, b)
	}
	if stop != agent.StopToolUse {
		for _, id := range t.tools {
			t.c.mutate(t.gen, id, func(e *agent.Entry) {
				e.Tool.Status, e.Tool.Note = agent.ToolFailed, "cut off before the call was complete"
			})
		}
		t.tools = map[string]int{}
	}
	if len(blocks) > 0 {
		t.c.remember(t.gen, agent.Message{Role: agent.RoleAssistant, Blocks: blocks})
	}

	return calls
}

// runCalls runs the calls of a step and keeps their results in order. The
// changes are settled together, so that the user is asked once. The reads that
// come before the first change run before it, the others after the last one:
// reads run concurrently (bounded), changes strictly one after the other. It
// returns false if the user canceled meanwhile.
func (t *turn) runCalls(calls []agent.ToolCall) bool {
	ids := make([]int, len(calls))
	var before, after, staged, alone []int
	for i := range calls {
		id := t.tools[calls[i].ID]
		if id == 0 {
			t.startTool(&calls[i])
			id = t.tools[calls[i].ID]
		}
		delete(t.tools, calls[i].ID)
		ids[i] = id
		switch {
		case t.c.o.Auto != nil && agent.Stages(t.c.o.Tools, calls[i]):
			staged = append(staged, i)
		case t.c.o.Tools.Describe(calls[i]).Mutating:
			alone = append(alone, i)
		case len(staged)+len(alone) == 0:
			before = append(before, i)
		default:
			after = append(after, i)
		}
	}

	results := make([]agent.Block, len(calls))
	run := func(i int) {
		results[i] = agent.Block{Kind: agent.BlockToolResult, Result: t.runCallWithID(&calls[i], ids[i])}
	}
	together := func(idx []int) {
		sem := make(chan struct{}, maxParallelReadCalls)
		var wg sync.WaitGroup
		for _, i := range idx {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				run(i)
			}()
		}
		wg.Wait()
	}
	together(before)
	t.settle(calls, ids, staged, results)
	for _, i := range alone {
		run(i)
	}
	together(after)
	t.c.remember(t.gen, agent.Message{Role: agent.RoleUser, Blocks: results})
	t.text = 0

	return t.ctx.Err() == nil
}

// settle plans the changes of a step, then has them decided on together.
func (t *turn) settle(calls []agent.ToolCall, ids, idx []int, results []agent.Block) {
	if len(idx) == 0 {
		return
	}
	var (
		ends []func(agent.ToolResult) agent.ToolResult
		ss   []agent.Staged
	)
	for _, i := range idx {
		ctx, end := t.begin(&calls[i], ids[i])
		ends = append(ends, end)
		ss = append(ss, agent.Stage(ctx, t.c.o.Tools, calls[i]))
	}
	for n, res := range t.c.o.Auto.Settle(ss) {
		var out agent.ToolResult
		if t.ctx.Err() != nil && !res.IsError {
			// It was made before the user canceled: say so.
			out = t.made(&calls[idx[n]], ids[idx[n]], res)
		} else {
			out = ends[n](res)
			if t.ctx.Err() != nil && res.Text != "canceled" {
				out.Text = canceledText + ": " + res.Text
				t.c.mutate(t.gen, ids[idx[n]], func(e *agent.Entry) {
					e.Tool.Note, e.Tool.Detail = firstLine(res.Text), capText(res.Text, maxDetail)
				})
			}
		}
		results[idx[n]] = agent.Block{Kind: agent.BlockToolResult, Result: out}
	}
}

// made records a change that was complete when the turn was canceled.
func (t *turn) made(call *agent.ToolCall, id int, res agent.ToolResult) agent.ToolResult {
	res.CallID = call.ID
	t.c.mutate(t.gen, id, func(e *agent.Entry) {
		e.Tool.Status, e.Tool.Note, e.Tool.Detail = agent.ToolDone, firstLine(res.Text), capText(res.Text, maxDetail)
	})

	return res
}

// progress is what the tool layer reported while a call ran.
type progress struct {
	mx     sync.Mutex
	status agent.ToolStatus
	note   string
}

func (t *turn) runCallWithID(call *agent.ToolCall, id int) agent.ToolResult {
	if t.ctx.Err() != nil {
		t.setStatus(id, agent.ToolCanceled, "")
		return agent.ToolResult{CallID: call.ID, Text: canceledText, IsError: true}
	}
	ctx, end := t.begin(call, id)

	return end(t.c.o.Tools.Call(ctx, *call))
}

// begin shows a call as running. It returns the context to run it with, and
// what to do with its result.
func (t *turn) begin(call *agent.ToolCall, id int) (callCtx context.Context, end func(agent.ToolResult) agent.ToolResult) {
	action := t.c.o.Tools.Describe(*call)
	t.c.mutate(t.gen, id, func(e *agent.Entry) {
		e.Tool.Action, e.Tool.Status = action, agent.ToolRunning
	})

	var p progress
	report := func(st agent.ToolStatus, note string) {
		p.mx.Lock()
		p.status, p.note = st, note
		p.mx.Unlock()
		if st == agent.ToolAwaitingApproval || st == agent.ToolRunning {
			t.setStatus(id, st, "")
		}
	}
	start := time.Now()

	return agent.WithReporter(t.ctx, report), func(res agent.ToolResult) agent.ToolResult {
		res.CallID = call.ID
		elapsed := time.Since(start)

		if t.ctx.Err() != nil {
			t.c.mutate(t.gen, id, func(e *agent.Entry) {
				e.Tool.Status, e.Tool.Note, e.Tool.Elapsed = agent.ToolCanceled, "", elapsed
			})
			return agent.ToolResult{CallID: call.ID, Text: canceledText, IsError: true}
		}
		p.mx.Lock()
		status, note := p.status, p.note
		p.mx.Unlock()

		t.c.mutate(t.gen, id, func(e *agent.Entry) {
			e.Tool.Status, e.Tool.Note = outcome(&res, status, note)
			e.Tool.Detail, e.Tool.Elapsed = capText(res.Text, maxDetail), elapsed
		})

		return res
	}
}

func (t *turn) setStatus(id int, st agent.ToolStatus, note string) {
	t.c.mutate(t.gen, id, func(e *agent.Entry) {
		e.Tool.Status, e.Tool.Note = st, note
	})
}

// outcome classifies a finished call from its result and what the tool layer reported.
func outcome(res *agent.ToolResult, reported agent.ToolStatus, note string) (status agent.ToolStatus, text string) {
	switch {
	case reported == agent.ToolDenied || reported == agent.ToolRefused:
		if note == "" {
			note = firstLine(res.Text)
		}
		return reported, note
	case res.IsError:
		if note == "" {
			note = firstLine(res.Text)
		}
		return agent.ToolFailed, note
	}
	if res.Truncated && !strings.Contains(note, "truncated") {
		note = strings.TrimSpace(note + " (truncated)")
	}

	return agent.ToolDone, note
}

const maxNote = 120

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return capText(line, maxNote)
}

// capText cuts s to at most n bytes at a rune boundary.
func capText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return s[:cut] + "…"
}
