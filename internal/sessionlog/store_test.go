// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package sessionlog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreAppendReadAndFold(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	store, err := NewStore(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	ev1, err := store.Append("s1", EventSessionCreated, SessionCreatedPayload{
		Title: "investigate pods",
		Mode:  "safety",
		Model: "claude-sonnet",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(1), ev1.Seq)
	assert.Equal(t, "s1", ev1.SessionID)

	ev2, err := store.Append("s1", EventUserPrompt, UserPromptPayload{
		Text:      "why is api crashlooping?",
		PromptGen: 2,
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(2), ev2.Seq)

	_, err = store.Append("s1", EventStatusChanged, StatusChangedPayload{
		Status: StatusWorking,
		Unread: false,
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventToolCall, ToolCallPayload{
		CallID: "call-1",
		Name:   "list_pods",
		Input:  json.RawMessage(`{"namespace":"prod"}`),
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventToolResult, ToolResultPayload{
		CallID: "call-1",
		Name:   "list_pods",
		Output: "api-0 CrashLoopBackOff",
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventAssistantDelta, AssistantDeltaPayload{
		Text:   "The api pod ",
		TurnID: "t1",
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventAssistantDone, AssistantDonePayload{
		Text:       "The api pod is OOMKilled.",
		TurnID:     "t1",
		StopReason: "end_turn",
	})
	require.NoError(t, err)

	// Stale summary from earlier PromptGen should be ignored.
	_, err = store.Append("s1", EventSummaryUpdated, SummaryUpdatedPayload{
		Summary:   "stale summary",
		PromptGen: 1,
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventSummaryUpdated, SummaryUpdatedPayload{
		Summary:   "api oom investigation",
		PromptGen: 2,
	})
	require.NoError(t, err)

	_, err = store.Append("s1", EventModeChanged, ModeChangedPayload{Mode: "auto"})
	require.NoError(t, err)

	_, err = store.Append("s1", EventModelChanged, ModelChangedPayload{Model: "claude-opus"})
	require.NoError(t, err)

	_, err = store.Append("s1", EventStatusChanged, StatusChangedPayload{
		Status: StatusIdle,
		Unread: true,
	})
	require.NoError(t, err)

	snap, ok := store.Snapshot("s1")
	require.True(t, ok)
	assert.Equal(t, "s1", snap.ID)
	assert.Equal(t, "investigate pods", snap.Title)
	assert.Equal(t, "api oom investigation", snap.Summary)
	assert.Equal(t, StatusIdle, snap.Status)
	assert.True(t, snap.Unread)
	assert.Equal(t, "auto", snap.Mode)
	assert.Equal(t, "claude-opus", snap.Model)
	assert.Equal(t, 1, snap.PromptCount)
	assert.Equal(t, uint64(2), snap.PromptGen)
	assert.Equal(t, uint64(12), snap.LastSeq)
	assert.False(t, snap.Closed)

	all, err := store.ReadSince("s1", 0)
	require.NoError(t, err)
	require.Len(t, all, 12)

	tail, err := store.ReadSince("s1", 10)
	require.NoError(t, err)
	require.Len(t, tail, 2)
	assert.Equal(t, uint64(11), tail[0].Seq)
	assert.Equal(t, uint64(12), tail[1].Seq)

	empty, err := store.ReadSince("s1", 12)
	require.NoError(t, err)
	assert.Empty(t, empty)

	folded, err := FoldEvents(all)
	require.NoError(t, err)
	assert.Equal(t, snap, folded)
}

func TestStorePendingApprovalLifecycle(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "sessions"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	_, err = store.Append("s-appr", EventSessionCreated, SessionCreatedPayload{Mode: "safety"})
	require.NoError(t, err)

	_, err = store.Append("s-appr", EventApprovalRequested, ApprovalRequestedPayload{
		ApprovalID: "appr-42",
		Summary:    "scale prod/api to 5 replicas",
		Diff:       "- replicas: 2\n+ replicas: 5",
		Clusters:   []string{"us-east", "eu-west"},
		CanTrust:   true,
	})
	require.NoError(t, err)

	snap, ok := store.Snapshot("s-appr")
	require.True(t, ok)
	assert.Equal(t, StatusNeedsApproval, snap.Status)
	require.NotNil(t, snap.PendingApproval)
	assert.Equal(t, "appr-42", snap.PendingApproval.ApprovalID)
	assert.Equal(t, "scale prod/api to 5 replicas", snap.PendingApproval.Summary)
	assert.Equal(t, "- replicas: 2\n+ replicas: 5", snap.PendingApproval.Diff)
	assert.Equal(t, []string{"us-east", "eu-west"}, snap.PendingApproval.Clusters)
	assert.True(t, snap.PendingApproval.CanTrust)

	// Mutating the returned snapshot must not mutate store state.
	snap.PendingApproval.Clusters[0] = "mutated"
	snap2, ok := store.Snapshot("s-appr")
	require.True(t, ok)
	assert.Equal(t, []string{"us-east", "eu-west"}, snap2.PendingApproval.Clusters)

	// Mismatched approval ID does not clear the active pending approval.
	_, err = store.Append("s-appr", EventApprovalResolved, ApprovalResolvedPayload{
		ApprovalID: "appr-other",
		Decision:   "deny",
	})
	require.NoError(t, err)
	snap3, ok := store.Snapshot("s-appr")
	require.True(t, ok)
	require.NotNil(t, snap3.PendingApproval)
	assert.Equal(t, "appr-42", snap3.PendingApproval.ApprovalID)

	// Matching approval ID clears pending approval and resumes working.
	_, err = store.Append("s-appr", EventApprovalResolved, ApprovalResolvedPayload{
		ApprovalID: "appr-42",
		Decision:   "approve",
	})
	require.NoError(t, err)

	snap4, ok := store.Snapshot("s-appr")
	require.True(t, ok)
	assert.Nil(t, snap4.PendingApproval)
	assert.Equal(t, StatusWorking, snap4.Status)
}

func TestStoreRestartPersistence(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")

	store1, err := NewStore(dir)
	require.NoError(t, err)

	_, err = store1.Append("alpha", EventSessionCreated, SessionCreatedPayload{
		Title: "alpha session",
		Mode:  "safety",
		Model: "model-a",
	})
	require.NoError(t, err)
	_, err = store1.Append("alpha", EventUserPrompt, UserPromptPayload{Text: "check nodes"})
	require.NoError(t, err)
	_, err = store1.Append("alpha", EventError, ErrorPayload{Message: "timeout", Kind: "network"})
	require.NoError(t, err)

	_, err = store1.Append("beta", EventSessionCreated, SessionCreatedPayload{Title: "beta session"})
	require.NoError(t, err)
	_, err = store1.Append("beta", EventSessionClosed, SessionClosedPayload{Reason: "user"})
	require.NoError(t, err)

	require.NoError(t, store1.Close())

	store2, err := NewStore(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, store2.Close()) }()

	snaps := store2.ListSnapshots()
	require.Len(t, snaps, 2)

	alpha, ok := store2.Snapshot("alpha")
	require.True(t, ok)
	assert.Equal(t, uint64(3), alpha.LastSeq)
	assert.Equal(t, 1, alpha.PromptCount)
	assert.Equal(t, StatusError, alpha.Status)
	assert.False(t, alpha.Closed)

	beta, ok := store2.Snapshot("beta")
	require.True(t, ok)
	assert.Equal(t, uint64(2), beta.LastSeq)
	assert.True(t, beta.Closed)

	// Sequence continues monotonically after restart.
	ev, err := store2.Append("alpha", EventUserPrompt, UserPromptPayload{Text: "retry"})
	require.NoError(t, err)
	assert.Equal(t, uint64(4), ev.Seq)

	events, err := store2.ReadSince("alpha", 0)
	require.NoError(t, err)
	require.Len(t, events, 4)
}

func TestStoreCrashRecoveryTruncatedTrailingLine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")

	store1, err := NewStore(dir)
	require.NoError(t, err)
	_, err = store1.Append("crash-sess", EventSessionCreated, SessionCreatedPayload{Title: "before crash"})
	require.NoError(t, err)
	_, err = store1.Append("crash-sess", EventUserPrompt, UserPromptPayload{Text: "hello"})
	require.NoError(t, err)
	require.NoError(t, store1.Close())

	// Simulate an unclean crash that left a partial JSON line without trailing newline.
	logPath := filepath.Join(dir, "crash-sess.jsonl")
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(`{"seq":3,"sessionId":"crash-sess","kind":"assistant.delta","payload":{"text":"trun`)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	// Restarting should tolerate the truncated trailing line and heal the tail.
	store2, err := NewStore(dir)
	require.NoError(t, err)

	snap, ok := store2.Snapshot("crash-sess")
	require.True(t, ok)
	assert.Equal(t, uint64(2), snap.LastSeq)
	assert.Equal(t, "before crash", snap.Title)

	events, err := store2.ReadSince("crash-sess", 0)
	require.NoError(t, err)
	require.Len(t, events, 2)

	// Appending after crash recovery must write a clean line that survives another restart.
	ev3, err := store2.Append("crash-sess", EventAssistantDone, AssistantDonePayload{Text: "recovered"})
	require.NoError(t, err)
	assert.Equal(t, uint64(3), ev3.Seq)
	require.NoError(t, store2.Close())

	store3, err := NewStore(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, store3.Close()) }()

	events3, err := store3.ReadSince("crash-sess", 0)
	require.NoError(t, err)
	require.Len(t, events3, 3)
	assert.Equal(t, EventAssistantDone, events3[2].Kind)
}

func TestStoreCorruptMidFileFailsVisibly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	require.NoError(t, os.MkdirAll(dir, 0o700))

	content := "{\"seq\":1,\"sessionId\":\"bad\",\"time\":\"2026-01-01T00:00:00Z\",\"kind\":\"session.created\"}\n" +
		"{not valid json}\n" +
		"{\"seq\":3,\"sessionId\":\"bad\",\"time\":\"2026-01-01T00:00:01Z\",\"kind\":\"user.prompt\",\"payload\":{\"text\":\"hi\"}}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.jsonl"), []byte(content), 0o600))

	_, err := NewStore(dir)
	require.Error(t, err)
}

func TestStorePermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "sessions")
	store, err := NewStore(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	_, err = store.Append("perm-sess", EventSessionCreated, SessionCreatedPayload{Title: "perms"})
	require.NoError(t, err)

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	fileInfo, err := os.Stat(filepath.Join(dir, "perm-sess.jsonl"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
}

func TestStoreInvalidSessionID(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "sessions"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	for _, badID := range []string{"", ".", "..", "../escape", "a/b", "a\\b", ".hidden", "has space"} {
		_, appendErr := store.Append(badID, EventSessionCreated, nil)
		require.ErrorIs(t, appendErr, ErrInvalidSessionID, "id=%q", badID)

		_, readErr := store.ReadSince(badID, 0)
		require.ErrorIs(t, readErr, ErrInvalidSessionID, "id=%q", badID)
	}
}

func TestStoreSubscribeReplayThenLiveAndConcurrentRace(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "sessions"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	// Seed 5 initial events before subscribing.
	_, err = store.Append("concurrent", EventSessionCreated, SessionCreatedPayload{Title: "race"})
	require.NoError(t, err)
	for i := range 4 {
		_, err = store.Append("concurrent", EventAssistantDelta, AssistantDeltaPayload{
			Text: fmt.Sprintf("pre-%d", i),
		})
		require.NoError(t, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Subscribe from seq 2 (should replay 3, 4, 5, then receive all live events).
	sessCh := store.SubscribeSession(ctx, "concurrent", 2)
	allCh := store.SubscribeAll(ctx)

	const (
		writers         = 4
		eventsPerWriter = 25
		totalLive       = writers * eventsPerWriter
	)

	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range eventsPerWriter {
				_, appendErr := store.Append("concurrent", EventAssistantDelta, AssistantDeltaPayload{
					Text: fmt.Sprintf("w%d-e%d", worker, i),
				})
				assert.NoError(t, appendErr)
			}
		}(w)
	}

	// Collect expected 3 replayed + totalLive live events in strict monotonic order.
	wantEvents := 3 + totalLive
	gotEvents := make([]Event, 0, wantEvents)
	for len(gotEvents) < wantEvents {
		select {
		case ev, ok := <-sessCh:
			require.True(t, ok, "session subscriber closed early at %d/%d", len(gotEvents), wantEvents)
			gotEvents = append(gotEvents, ev)
		case <-ctx.Done():
			t.Fatalf("timed out waiting for session events: got %d/%d", len(gotEvents), wantEvents)
		}
	}

	wg.Wait()

	for i := range gotEvents {
		expectedSeq := uint64(3 + i)
		assert.Equal(t, expectedSeq, gotEvents[i].Seq)
	}

	// Drain SubscribeAll until we observe the final LastSeq.
	finalSeq := uint64(5 + totalLive)
	var lastSnap SessionSnapshot
	for lastSnap.LastSeq < finalSeq {
		select {
		case snap, ok := <-allCh:
			require.True(t, ok, "all subscriber closed early at seq %d", lastSnap.LastSeq)
			if snap.ID == "concurrent" {
				assert.GreaterOrEqual(t, snap.LastSeq, lastSnap.LastSeq)
				lastSnap = snap
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for final snapshot: got seq %d, want %d", lastSnap.LastSeq, finalSeq)
		}
	}
	assert.Equal(t, finalSeq, lastSnap.LastSeq)

	// Canceling context closes both subscriber channels cleanly.
	cancel()
	for range sessCh {
	}
	for range allCh {
	}
}
