// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package watch

import (
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/labels"
)

func TestCachedInformer_NoneYet(t *testing.T) {
	conn := &countingConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	f.Start("ns1")
	t.Cleanup(f.Terminate)

	inf, ok := f.CachedInformer("ns1", client.RsGVR)
	assert.False(t, ok)
	assert.Nil(t, inf)
	assert.Zero(t, conn.calls.Load(), "CachedInformer must not call CanI")
}

func TestCachedInformer_ReturnsExistingWithoutCanI(t *testing.T) {
	conn := &countingConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	now := time.Now()
	f.rbac.now = func() time.Time { return now }
	f.rbac.ttl = 10 * time.Second
	f.Start("ns1")
	t.Cleanup(f.Terminate)

	want, err := f.CanForResource("ns1", client.RsGVR, client.ListAccess)
	require.NoError(t, err)
	callsAfterCreate := conn.calls.Load()

	// Expire RBAC cache and verify CachedInformer returns the existing informer with 0 CanI calls.
	now = now.Add(time.Minute)
	got, ok := f.CachedInformer("ns1", client.RsGVR)
	assert.True(t, ok)
	assert.Equal(t, want, got)
	assert.Equal(t, callsAfterCreate, conn.calls.Load())
}

func TestCachedInformer_ClearedOnTerminate(t *testing.T) {
	conn := &countingConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	f.Start("ns1")

	_, err := f.CanForResource("ns1", client.RsGVR, client.ListAccess)
	require.NoError(t, err)
	_, ok := f.CachedInformer("ns1", client.RsGVR)
	require.True(t, ok)

	f.Terminate()
	inf, ok := f.CachedInformer("ns1", client.RsGVR)
	assert.False(t, ok)
	assert.Nil(t, inf)
}

func TestCachedInformer_ClearedOnEviction(t *testing.T) {
	// Restrict cluster-wide monitor access so each namespace gets its own factory.
	conn := nsOnlyConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	f.maxNS = 2
	f.Start("ns1")
	t.Cleanup(f.Terminate)

	_, err := f.CanForResource("ns1", client.RsGVR, client.ListAccess)
	require.NoError(t, err)
	_, err = f.CanForResource("ns2", client.RsGVR, client.ListAccess)
	require.NoError(t, err)

	_, ok := f.CachedInformer("ns1", client.RsGVR)
	require.True(t, ok)

	// Creating ns3 evicts ns1.
	_, err = f.CanForResource("ns3", client.RsGVR, client.ListAccess)
	require.NoError(t, err)

	inf, ok := f.CachedInformer("ns1", client.RsGVR)
	assert.False(t, ok)
	assert.Nil(t, inf)

	_, ok = f.CachedInformer("ns2", client.RsGVR)
	assert.True(t, ok)
	_, ok = f.CachedInformer("ns3", client.RsGVR)
	assert.True(t, ok)
}

func TestListWaitFalse_RefreshesNamespaceLRU(t *testing.T) {
	conn := nsOnlyConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	f.maxNS = 2
	f.Start("ns1")
	t.Cleanup(f.Terminate)

	_, err := f.List(client.RsGVR, "ns1", false, labels.Everything())
	require.NoError(t, err)
	_, err = f.List(client.RsGVR, "ns2", false, labels.Everything())
	require.NoError(t, err)

	// Reading ns1 via cache-hit path refreshes its LRU entry so ns2 is evicted instead.
	_, err = f.List(client.RsGVR, "ns1", false, labels.Everything())
	require.NoError(t, err)

	_, err = f.List(client.RsGVR, "ns3", false, labels.Everything())
	require.NoError(t, err)

	_, ok := f.CachedInformer("ns1", client.RsGVR)
	assert.True(t, ok, "actively read ns1 must not be evicted")
	_, ok = f.CachedInformer("ns2", client.RsGVR)
	assert.False(t, ok, "idle ns2 should be evicted")
	_, ok = f.CachedInformer("ns3", client.RsGVR)
	assert.True(t, ok)
}

func TestListWaitFalse_DoesNotCallCanIAfterRBACExpiry(t *testing.T) {
	conn := &countingConn{dynConn: dynConn{dial: newRsDial()}}
	f := NewFactory(conn)
	now := time.Now()
	f.rbac.now = func() time.Time { return now }
	f.rbac.ttl = 10 * time.Second
	f.Start("ns1")
	t.Cleanup(f.Terminate)

	// First List checks access and creates the informer.
	_, err := f.List(client.RsGVR, "ns1", false, labels.Everything())
	require.NoError(t, err)
	initialCalls := conn.calls.Load()
	require.GreaterOrEqual(t, initialCalls, int64(1))

	// Advance past RBAC TTL: wait=false List must read from the already-made
	// informer without calling CanI again.
	now = now.Add(time.Minute)
	_, err = f.List(client.RsGVR, "ns1", false, labels.Everything())
	require.NoError(t, err)
	assert.Equal(t, initialCalls, conn.calls.Load())

	readInf, _ := f.ReadState(client.RsGVR, "ns1")
	assert.NotNil(t, readInf)
}
