// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet

import (
	"errors"
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/watch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type usableTestConn struct {
	client.Connection
}

func TestSessionUsable(t *testing.T) {
	var nilSess *Session
	assert.True(t, nilSess.Usable(PurposeRead).Refused())
	assert.True(t, nilSess.Usable(PurposeWrite).Refused())

	// Disconnected session (no conn/factory) is always refused.
	disconn := newSession("alpha", "alpha", "", 2, nil)
	res := disconn.Usable(PurposeRead)
	assert.True(t, res.Refused())
	assert.Contains(t, res.Reason, `"alpha"`)
	assert.Contains(t, res.Reason, "not connected")

	// Connected session transitions through Live, Syncing, Stale, Offline, Connecting.
	conn := &usableTestConn{}
	s := newSession("beta", "beta", "", 2, nil)
	s.conn = conn
	s.factory = watch.NewFactory(conn)

	s.MarkLive()
	assert.True(t, s.Usable(PurposeRead).OK())
	assert.True(t, s.Usable(PurposeWrite).OK())

	s.MarkSyncing()
	assert.True(t, s.Usable(PurposeRead).OK())
	assert.True(t, s.Usable(PurposeWrite).OK())

	// Single failure -> Stale (Warn for both read and write).
	s.lastErr = errors.New("connection reset")
	s.health.SetState(Stale)
	rRead := s.Usable(PurposeRead)
	assert.True(t, rRead.Warn())
	assert.Contains(t, rRead.Reason, `"beta"`)
	assert.Contains(t, rRead.Reason, "connection reset")
	assert.Contains(t, rRead.Reason, "stale")

	rWrite := s.Usable(PurposeWrite)
	assert.True(t, rWrite.Warn())
	assert.Contains(t, rWrite.Reason, `"beta"`)
	assert.Contains(t, rWrite.Reason, "connection reset")
	assert.Contains(t, rWrite.Reason, "stale")

	// Offline -> Refused.
	s.health.SetState(Offline)
	rOff := s.Usable(PurposeWrite)
	assert.True(t, rOff.Refused())
	assert.Contains(t, rOff.Reason, `"beta"`)
	assert.Contains(t, rOff.Reason, "unreachable")

	// Connecting -> Refused.
	s.health.SetState(Connecting)
	rConn := s.Usable(PurposeRead)
	assert.True(t, rConn.Refused())
	assert.Contains(t, rConn.Reason, `"beta"`)
	assert.Contains(t, rConn.Reason, "connecting")
}

func TestFleetResolve(t *testing.T) {
	var nilFleet *Fleet
	s, res := nilFleet.Resolve("alpha", PurposeRead)
	assert.Nil(t, s)
	assert.True(t, res.Refused())

	conn := &usableTestConn{}
	alpha := newSession("alpha", "alpha", "", 2, nil)
	alpha.conn = conn
	alpha.factory = watch.NewFactory(conn)
	alpha.MarkLive()

	fl := &Fleet{
		sessions: map[ClusterName]*Session{"alpha": alpha},
	}

	// Unknown cluster -> Refused.
	s, res = fl.Resolve("missing", PurposeWrite)
	assert.Nil(t, s)
	assert.True(t, res.Refused())
	assert.Contains(t, res.Reason, "unknown cluster")

	// Known live cluster -> OK.
	s, res = fl.Resolve("alpha", PurposeWrite)
	require.NotNil(t, s)
	assert.True(t, res.OK())

	// Degraded cluster -> Warn.
	alpha.mx.Lock()
	alpha.lastErr = errors.New("timeout")
	alpha.mx.Unlock()
	alpha.health.SetState(Stale)

	s, res = fl.Resolve("alpha", PurposeWrite)
	require.NotNil(t, s)
	assert.True(t, res.Warn())
	assert.Contains(t, res.Reason, "timeout")
}
