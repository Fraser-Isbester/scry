// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package loop

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func user(text string) agent.Message {
	return agent.Message{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText, Text: text}}}
}

func use(id, tool, cluster string) agent.Message {
	args, _ := json.Marshal(map[string]string{"cluster": cluster})

	return agent.Message{Role: agent.RoleAssistant, Blocks: []agent.Block{
		{Kind: agent.BlockToolUse, Call: agent.ToolCall{ID: id, Name: tool, Args: args}},
	}}
}

func result(id, text string) agent.Message {
	return agent.Message{Role: agent.RoleUser, Blocks: []agent.Block{
		{Kind: agent.BlockToolResult, Result: agent.ToolResult{CallID: id, Text: text}},
	}}
}

func answer(text string) agent.Message {
	return agent.Message{Role: agent.RoleAssistant, Blocks: []agent.Block{{Kind: agent.BlockText, Text: text}}}
}

// pairs checks every tool use is answered by the next message, and no result is orphaned.
func pairs(t *testing.T, msgs []agent.Message) {
	t.Helper()

	for i := range msgs {
		uses := map[string]bool{}
		for j := range msgs[i].Blocks {
			if b := &msgs[i].Blocks[j]; b.Kind == agent.BlockToolUse {
				uses[b.Call.ID] = true
			}
		}
		if len(uses) > 0 {
			require.Less(t, i+1, len(msgs), "tool use at the end")
			for j := range msgs[i+1].Blocks {
				if b := &msgs[i+1].Blocks[j]; b.Kind == agent.BlockToolResult {
					delete(uses, b.Result.CallID)
				}
			}
			assert.Empty(t, uses, "unanswered tool uses at message %d", i)
		}
		for j := range msgs[i].Blocks {
			b := &msgs[i].Blocks[j]
			if b.Kind == agent.BlockToolResult {
				require.Positive(t, i, "result first")
				found := false
				for k := range msgs[i-1].Blocks {
					p := &msgs[i-1].Blocks[k]
					found = found || (p.Kind == agent.BlockToolUse && p.Call.ID == b.Result.CallID)
				}
				assert.True(t, found, "orphan result %s", b.Result.CallID)
			}
		}
	}
	require.NotEmpty(t, msgs)
	assert.True(t, isTurnStart(&msgs[0]), "history starts with a user message")
}

func big(n int) string { return strings.Repeat("x", n) }

func TestFitUnderBudgetChangesNothing(t *testing.T) {
	h := []agent.Message{user("hi"), use("a", "get_resource", "c1"), result("a", big(100)), answer("ok")}
	got := fit(h, 10, 1000)
	assert.Equal(t, h, got)
	got[0].Blocks[0].Text = "changed"
	assert.Equal(t, "hi", h[0].Blocks[0].Text, "the stored history is never modified")
}

func TestFitElidesOldResultsFirst(t *testing.T) {
	h := []agent.Message{
		user("one"), use("a", "get_resource", "prod-us"), result("a", big(4000)), answer("a1"),
		user("two"), use("b", "list_resources", "prod-eu"), result("b", big(4000)), answer("a2"),
		user("three"),
	}
	got := fit(h, 0, 1500)
	pairs(t, got)
	require.Len(t, got, len(h), "no turn is dropped when eliding is enough")
	assert.Equal(t, "[earlier result elided: get_resource @prod-us, 4000 bytes]", got[2].Blocks[0].Result.Text)
	assert.Equal(t, big(4000), got[6].Blocks[0].Result.Text, "the newest result survives while there is room")
}

func TestFitDropsWholeTurns(t *testing.T) {
	var h []agent.Message
	for _, id := range []string{"a", "b", "c"} {
		h = append(h, user("q "+id), use(id, "get_resource", "c1"), result(id, big(400)), answer("done "+id))
	}
	h = append(h, user("latest"))
	got := fit(h, 0, 25)
	pairs(t, got)
	assert.Equal(t, "latest", got[len(got)-1].Blocks[0].Text)
	assert.Less(t, len(got), len(h))
	assert.Equal(t, agent.RoleUser, got[0].Role)
}

func TestFitKeepsLatestTurnWhole(t *testing.T) {
	h := []agent.Message{
		user("old"), answer("old answer"),
		user("now"), use("a", "t", "c1"), result("a", big(8000)), use("b", "t", "c1"), result("b", big(8000)),
	}
	got := fit(h, 0, 500)
	pairs(t, got)
	assert.Equal(t, "now", got[0].Blocks[0].Text, "older turns are dropped, the latest is kept")
	assert.Contains(t, got[2].Blocks[0].Result.Text, "elided", "its older results are elided")
	assert.Equal(t, big(8000), got[4].Blocks[0].Result.Text, "the result the model has to read now is not")
}

func TestFitKeepsSingleTurnEvenIfHuge(t *testing.T) {
	got := fit([]agent.Message{user(big(100000))}, 0, 100)
	require.Len(t, got, 1)
}

func TestElidedPlaceholderIsNotLongerThanText(t *testing.T) {
	r := agent.ToolResult{CallID: "a", Text: "short"}
	elideResult(&r, callRef{tool: "get_resource", cluster: "c1"})
	assert.Equal(t, "short", r.Text)
}

func TestIsTurnStart(t *testing.T) {
	assert.True(t, isTurnStart(&agent.Message{Role: agent.RoleUser, Blocks: []agent.Block{{Kind: agent.BlockText}}}))
	assert.False(t, isTurnStart(&agent.Message{Role: agent.RoleAssistant}))
	r := result("a", "x")
	assert.False(t, isTurnStart(&r))
}

func TestFixedTokens(t *testing.T) {
	specs := []agent.ToolSpec{{Name: "abcd", Description: "efgh", InputSchema: json.RawMessage("ijkl")}}
	assert.Equal(t, (8+12)/4, fixedTokens(strings.Repeat("s", 8), specs))
}

func TestCapText(t *testing.T) {
	assert.Equal(t, "abc", capText("abc", 5))
	assert.Equal(t, "ab…", capText("abcdef", 2))
	assert.Equal(t, "…", capText("é", 1), "never cuts a rune in two")
}

func thinking(m agent.Message) agent.Message {
	b := agent.Block{Kind: agent.BlockOpaque, Provider: "anthropic", Raw: json.RawMessage(`{"type":"thinking"}`)}
	m.Blocks = append([]agent.Block{b}, m.Blocks...)

	return m
}

func thoughts(msgs []agent.Message) []int {
	var at []int
	for i := range msgs {
		for j := range msgs[i].Blocks {
			if msgs[i].Blocks[j].Kind == agent.BlockOpaque {
				at = append(at, i)
			}
		}
	}

	return at
}

// The system prompt changes with every turn, and a model may refuse thinking
// that was about another one.
func TestFitKeepsTheThinkingOfThisTurnOnly(t *testing.T) {
	h := []agent.Message{
		user("a"), thinking(use("1", "get", "c")), result("1", "r"), thinking(answer("b")),
		user("c"), thinking(use("2", "get", "c")), result("2", "r"),
	}
	got := fit(h, 0, 1000)
	assert.Equal(t, []int{5}, thoughts(got))
	assert.Len(t, got, len(h))
	pairs(t, got)
	assert.Equal(t, []int{1, 3, 5}, thoughts(h), "the history itself is kept")
}

// Thinking is about what came before it: once that is shortened, it goes too.
func TestFitDropsThinkingAboutWhatItShortened(t *testing.T) {
	h := []agent.Message{
		user("a"), use("1", "get", "c"), result("1", big(4000)), answer("b"),
		user("c"), thinking(use("2", "get", "c")), result("2", "r"),
	}
	got := fit(h, 0, 500)
	assert.Empty(t, thoughts(got))
	pairs(t, got)
}

func TestFitLeavesNoEmptyMessage(t *testing.T) {
	only := agent.Message{Role: agent.RoleAssistant}
	got := fit([]agent.Message{user("a"), thinking(only), user("b")}, 0, 1000)
	for i := range got {
		assert.NotEmpty(t, got[i].Blocks, "message %d", i)
	}
}

func TestStripProviderState(t *testing.T) {
	signedUse := use("1", "get", "c")
	signedUse.Blocks[0].Raw = json.RawMessage(`{"google":{"thought_signature":"abc"}}`)
	signedUse.Blocks[0].Provider = "openai"

	h := []agent.Message{
		user("hi"),
		thinking(agent.Message{Role: agent.RoleAssistant}),
		thinking(signedUse),
		result("1", "ok"),
		answer("done"),
	}
	got := stripProviderState(h)
	require.Len(t, got, 4, "empty thinking-only message is dropped")
	assert.Empty(t, thoughts(got))
	require.Len(t, got[1].Blocks, 1)
	assert.Equal(t, agent.BlockToolUse, got[1].Blocks[0].Kind)
	assert.Nil(t, got[1].Blocks[0].Raw)
	assert.Empty(t, got[1].Blocks[0].Provider)
	assert.Equal(t, "done", got[3].Blocks[0].Text)
}
