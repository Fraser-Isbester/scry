// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/agent"
	"github.com/fraser-isbester/scry/internal/agent/agenttest"
	"github.com/fraser-isbester/scry/internal/agent/watch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type watchTestEventSource struct {
	ch chan watch.K8sEvent
}

func (s *watchTestEventSource) Subscribe(_ context.Context, _ *watch.Spec) (<-chan watch.K8sEvent, error) {
	return s.ch, nil
}

func findWatchToolSet(t *testing.T, extra []agent.Named) agent.ToolSet {
	t.Helper()
	for _, n := range extra {
		if n.Prefix == "watch" {
			return n.Set
		}
	}
	t.Fatal("watch toolset not registered in ExtraTools")
	return nil
}

//nolint:funlen // One scenario, told in order.
func TestAgentWatchRoutesToOwningSession(t *testing.T) {
	e := newWireEnv(t, true)
	e.app.agentQueue = e.pump.post

	src := &watchTestEventSource{ch: make(chan watch.K8sEvent, 4)}
	fired := make(chan struct{}, 4)
	e.app.agentWatch = watch.NewManager(&watch.Options{
		K8sEvents: src,
		OnFire: func(ev watch.FireEvent) {
			e.app.agentQ(func() {
				e.app.handleWatchFire(ev)
				fired <- struct{}{}
			})
		},
	})
	waitFired := func() {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case <-fired:
				return
			case fn := <-e.pump.ch:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for watch OnFire")
			}
		}
	}

	var convs []*agenttest.Conversation
	var watchSets []agent.ToolSet
	e.app.SetAgentOpener(func(_ context.Context, deps agent.Deps) (agent.Conversation, error) {
		c := agenttest.NewConversation(testInfo())
		convs = append(convs, c)
		watchSets = append(watchSets, findWatchToolSet(t, deps.ExtraTools))
		return c, nil
	})
	e.push("pods")
	e.size(160, 40)

	// Open Agent #1 and register a triage watch from Agent #1's watch toolset.
	e.app.showAgent(true)
	require.Len(t, e.app.agentSessions, 1)
	sess1 := e.app.agentSessions[0]
	conv1 := convs[0]

	res := watchSets[0].Call(context.Background(), agent.ToolCall{
		ID:   "w1",
		Name: "watch_condition",
		Args: json.RawMessage(`{
			"label": "api pod killed",
			"kind": "k8s_event",
			"cluster": "prod",
			"reason": "Killing",
			"on_fire": "triage"
		}`),
	})
	require.False(t, res.IsError, res.Text)

	// Switch to Agent #2 so Agent #2 is now the active tab and a.agentPanel.
	e.app.newAgentSession()
	require.Len(t, e.app.agentSessions, 2)
	sess2 := e.app.agentSessions[1]
	conv2 := convs[1]
	require.Equal(t, sess2.ID, e.app.activeSessionID)
	require.Same(t, sess2.Panel, e.app.agentPanel)

	// Keep Agent #1's triage turn in-flight so we can observe the working tab state.
	conv1.Queue(agenttest.NewScript().Hang())

	// Trigger the watch: must route to Agent #1, not Agent #2.
	src.ch <- watch.K8sEvent{
		Cluster: "prod",
		Reason:  "Killing",
		Message: "Stopping container api",
	}
	waitFired()

	require.Len(t, conv1.SubmittedEvents(), 1, "owning session #1 receives the triage prompt")
	assert.Contains(t, conv1.SubmittedEvents()[0], "api pod killed")
	assert.Empty(t, conv2.SubmittedEvents(), "active session #2 must not receive session #1's watch")
	assert.True(t, sess1.Unread, "inactive owning session #1 is marked unread")
	assert.False(t, sess2.Unread, "active session #2 stays read")
	assert.True(t, sess1.Panel.Busy(), "owning session #1 is busy running triage")
	assert.False(t, sess2.Panel.Busy(), "active session #2 stays idle")

	tabs := e.app.agentTabs()
	require.Len(t, tabs, 2)
	assert.Equal(t, tabStateWorking, tabs[0].State, "tab #1 shows working while triage runs")
	assert.Equal(t, tabStateIdle, tabs[1].State, "tab #2 stays idle")

	// When triage ends while Agent #2 is still active, tab #1 shows unread (●).
	conv1.Cancel()
	deadline := time.After(5 * time.Second)
	for sess1.Panel.Busy() {
		select {
		case fn := <-e.pump.ch:
			fn()
		case <-deadline:
			t.Fatal("timed out waiting for session #1 turn end")
		}
	}
	tabs = e.app.agentTabs()
	assert.Equal(t, tabStateUnread, tabs[0].State, "tab #1 shows unread after triage finishes")
	assert.Equal(t, tabStateIdle, tabs[1].State)

	// Also verify notify-only watch routes to Agent #1 and marks it unread immediately.
	sess1.Unread = false
	res2 := watchSets[0].Call(context.Background(), agent.ToolCall{
		ID:   "w2",
		Name: "watch_condition",
		Args: json.RawMessage(`{
			"label": "api OOM",
			"kind": "k8s_event",
			"reason": "OOMKilled",
			"on_fire": "notify"
		}`),
	})
	require.False(t, res2.IsError, res2.Text)

	src.ch <- watch.K8sEvent{Reason: "OOMKilled", Message: "Exit code 137"}
	waitFired()

	assert.True(t, sess1.Unread, "notify watch marks inactive owning session #1 unread")
	assert.False(t, sess2.Unread)
	tabs = e.app.agentTabs()
	assert.Equal(t, tabStateUnread, tabs[0].State)
	assert.Equal(t, tabStateIdle, tabs[1].State)
	assert.Empty(t, conv2.SubmittedEvents())
}

func TestAgentWatchMarksUnreadWhenDrawerClosedAndFallsBackIfOwnerClosed(t *testing.T) {
	e := newWireEnv(t, true)
	e.app.agentQueue = e.pump.post

	var convs []*agenttest.Conversation
	e.app.SetAgentOpener(func(_ context.Context, _ agent.Deps) (agent.Conversation, error) {
		c := agenttest.NewConversation(testInfo())
		convs = append(convs, c)
		return c, nil
	})
	e.push("pods")
	e.size(160, 40)

	e.app.showAgent(true)
	sess1 := e.app.agentSessions[0]
	e.app.hideAgent()
	require.False(t, e.app.agentBody.shown)

	// Watch firing for active session while drawer is closed marks it unread.
	e.app.handleWatchFire(watch.FireEvent{
		ID:        "w-closed",
		Label:     "closed-drawer",
		Reason:    "k8s event OOMKilled",
		Action:    watch.ActionNotify,
		SessionID: sess1.ID,
	})
	assert.True(t, sess1.Unread)
	tabs := e.app.agentTabs()
	require.Len(t, tabs, 1)
	assert.Equal(t, tabStateUnread, tabs[0].State)

	// Open session #2, close session #1, then fire a watch owned by the closed session #1:
	// it must fall back to the active session #2 without panicking.
	e.app.newAgentSession()
	sess2 := e.app.agentSessions[1]
	conv2 := convs[1]
	require.NoError(t, e.app.closeAgentSession(sess1.ID))

	e.app.handleWatchFire(watch.FireEvent{
		ID:        "w-orphan",
		Label:     "orphaned watch",
		Reason:    "k8s event Killing",
		Action:    watch.ActionTriage,
		SessionID: sess1.ID,
	})
	assert.Len(t, conv2.SubmittedEvents(), 1)
	assert.Contains(t, conv2.SubmittedEvents()[0], "orphaned watch")
	assert.False(t, sess2.Unread, "active visible session does not become unread")
}
