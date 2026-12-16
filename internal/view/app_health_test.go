// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"sync/atomic"
	"testing"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config/mock"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/watch"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// toggleConn is a connection whose reachability can be flipped.
type toggleConn struct {
	client.Connection
	up atomic.Bool
}

func (c *toggleConn) CheckConnectivity() bool { return c.up.Load() }
func (*toggleConn) ActiveContext() string     { return "ct-1" }
func (*toggleConn) ConnectionOK() bool        { return true }

func TestRefreshClusterFailuresDoNotExit(t *testing.T) {
	cfg := mock.NewMockConfig(t)
	conn := &toggleConn{Connection: mock.NewMockConnection()}
	cfg.SetConnection(conn)

	a := NewApp(cfg)
	a.factory = watch.NewFactory(conn)
	a.clusterModel = model.NewClusterInfo(a.factory, "v", cfg.Bosun)
	a.initFleet()
	require.NotNil(t, a.currentSession())

	limit := int(cfg.Bosun.MaxConnRetry)
	require.Positive(t, limit)

	// Fail well past the threshold: app must stay up and report Failed.
	for range limit + 3 {
		require.Error(t, a.refreshCluster(t.Context()))
	}
	assert.Equal(t, fleet.Offline, a.currentSession().Health())
	assert.False(t, a.ConOK())
	assert.Empty(t, ExitStatus)
}
