// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package server

import (
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"github.com/fraser-isbester/scry/internal/sessionlog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Sending happens under the lock of a session, so it must never wait.
func TestRunnerThatDoesNotReadIsDetached(t *testing.T) {
	r := &attachedRunner{id: "ext", out: make(chan *scryv1.DaemonMessage, 1), done: make(chan struct{})}
	require.True(t, r.send(&scryv1.DaemonMessage{}))
	assert.False(t, r.send(&scryv1.DaemonMessage{}))
	assert.True(t, r.left())
	<-r.out
	assert.False(t, r.send(&scryv1.DaemonMessage{}), "it stays detached")
}

// MarkRead logs the status it read, which would withdraw an approval asked for
// in between.
func TestMarkReadWaitsForTheSession(t *testing.T) {
	store, err := sessionlog.NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	_, err = store.Append("s1", sessionlog.EventStatusChanged, sessionlog.StatusChangedPayload{Status: sessionlog.StatusIdle, Unread: true})
	require.NoError(t, err)
	srv := &Server{sessions: store}

	unlock := srv.lockSession("s1")
	done := make(chan error, 1)
	go func() {
		_, markErr := (&agentService{srv: srv}).MarkRead(t.Context(), &scryv1.MarkReadRequest{SessionId: "s1"})
		done <- markErr
	}()
	select {
	case <-done:
		t.Fatal("MarkRead did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	_, err = store.Append("s1", sessionlog.EventApprovalRequested, sessionlog.ApprovalRequestedPayload{ApprovalID: "a1"})
	require.NoError(t, err)
	unlock()
	require.NoError(t, <-done)
	snap, _ := store.Snapshot("s1")
	assert.NotNil(t, snap.PendingApproval)
	assert.False(t, snap.Unread)
}
