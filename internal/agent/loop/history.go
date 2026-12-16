// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/fraser-isbester/bosun/internal/agent"
)

// bytesPerToken is the rough size of a token, for budgeting.
const bytesPerToken = 4

// fixedTokens estimates what every request carries: the system prompt and the tool specs.
func fixedTokens(system string, specs []agent.ToolSpec) int {
	n := len(system)
	for i := range specs {
		n += len(specs[i].Name) + len(specs[i].Description) + len(specs[i].InputSchema)
	}

	return n / bytesPerToken
}

func tokensOf(msgs []agent.Message) int {
	var n int
	for i := range msgs {
		for j := range msgs[i].Blocks {
			b := &msgs[i].Blocks[j]
			n += len(b.Text) + len(b.Call.Name) + len(b.Call.Args) + len(b.Result.Text) + len(b.Raw)
		}
	}

	return n / bytesPerToken
}

func isTurnStart(m *agent.Message) bool {
	if m.Role != agent.RoleUser {
		return false
	}
	for i := range m.Blocks {
		if m.Blocks[i].Kind == agent.BlockToolResult {
			return false
		}
	}

	return true
}

// dropThinking removes the reasoning of the messages before end, and a message
// that held nothing else. Models may refuse, or misread, reasoning that comes
// back after something ahead of it changed.
func dropThinking(msgs []agent.Message, end int) []agent.Message {
	out := msgs[:0]
	for i := range msgs {
		if i < end {
			msgs[i].Blocks = slices.DeleteFunc(msgs[i].Blocks, func(b agent.Block) bool { return b.Kind == agent.BlockOpaque })
			if len(msgs[i].Blocks) == 0 {
				continue
			}
		}
		out = append(out, msgs[i])
	}

	return out
}

func lastTurnStart(msgs []agent.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if isTurnStart(&msgs[i]) {
			return i
		}
	}

	return 0
}

// fit returns a copy of the history that fits the budget, as estimated.
//
// The reasoning of earlier turns is left out, as the system prompt changed
// since, and all of it once anything is shortened.
//
// It first elides the oldest tool results, then drops whole old turns, then
// elides the results of the latest turn but the last ones. A tool use and its
// result are never separated: turns are dropped whole, and an elided result
// keeps its place.
func fit(msgs []agent.Message, fixed, budget int) []agent.Message {
	out := cloneMessages(msgs)
	out = dropThinking(out, lastTurnStart(out))
	over := func() bool { return fixed+tokensOf(out) > budget }
	if !over() {
		return out
	}

	out = dropThinking(out, len(out))
	lastTurn := lastTurnStart(out)
	calls := callIndex(out)
	elide := func(from, to int) {
		for i := from; i < to && over(); i++ {
			for j := range out[i].Blocks {
				if b := &out[i].Blocks[j]; b.Kind == agent.BlockToolResult {
					elideResult(&b.Result, calls[b.Result.CallID])
				}
				if !over() {
					return
				}
			}
		}
	}

	elide(0, lastTurn)
	for over() {
		next := slices.IndexFunc(out[1:], func(m agent.Message) bool { return isTurnStart(&m) })
		if next < 0 {
			break
		}
		out = out[next+1:]
	}
	elide(0, len(out)-1)

	return out
}

// callRef is what an elided result says about its call.
type callRef struct{ tool, cluster string }

func callIndex(msgs []agent.Message) map[string]callRef {
	idx := make(map[string]callRef)
	for i := range msgs {
		for j := range msgs[i].Blocks {
			b := &msgs[i].Blocks[j]
			if b.Kind != agent.BlockToolUse {
				continue
			}
			var a struct {
				Cluster string `json:"cluster"`
			}
			_ = json.Unmarshal(b.Call.Args, &a)
			idx[b.Call.ID] = callRef{tool: b.Call.Name, cluster: a.Cluster}
		}
	}

	return idx
}

func elideResult(r *agent.ToolResult, ref callRef) {
	note := fmt.Sprintf("[earlier result elided: %s", ref.tool)
	if ref.cluster != "" {
		note += " @" + ref.cluster
	}
	note += fmt.Sprintf(", %d bytes]", len(r.Text))
	if len(r.Text) <= len(note) {
		return
	}
	r.Text, r.Truncated = note, false
}

// stripProviderState removes provider-private reasoning blocks and tool-call
// signatures from history when switching models, so the new model never sees
// another model's opaque blocks or thought signatures.
func stripProviderState(msgs []agent.Message) []agent.Message {
	out := make([]agent.Message, 0, len(msgs))
	for i := range msgs {
		blocks := make([]agent.Block, 0, len(msgs[i].Blocks))
		for j := range msgs[i].Blocks {
			b := msgs[i].Blocks[j]
			if b.Kind == agent.BlockOpaque {
				continue
			}
			b.Raw, b.Provider = nil, ""
			blocks = append(blocks, b)
		}
		if len(blocks) == 0 {
			continue
		}
		out = append(out, agent.Message{Role: msgs[i].Role, Blocks: blocks})
	}

	return out
}

func cloneMessages(msgs []agent.Message) []agent.Message {
	out := make([]agent.Message, len(msgs))
	for i := range msgs {
		out[i] = agent.Message{Role: msgs[i].Role, Blocks: slices.Clone(msgs[i].Blocks)}
	}

	return out
}
