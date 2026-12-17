// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package watch

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestChangeMeterWindow(t *testing.T) {
	var m changeMeter
	t0 := time.Unix(1_000_000, 0)
	for range 5 {
		m.add(t0)
	}
	m.add(t0.Add(3 * time.Second))

	assert.Equal(t, uint64(6), m.count(t0.Add(3*time.Second), 10*time.Second))
	assert.Equal(t, uint64(1), m.count(t0.Add(3*time.Second), time.Second), "only the last second")
	assert.Equal(t, uint64(1), m.count(t0.Add(12*time.Second), 10*time.Second), "the first five aged out")
	assert.Zero(t, m.count(t0.Add(30*time.Second), 10*time.Second))

	// A slot that came round again starts from zero.
	m.add(t0.Add(meterSlots * time.Second))
	assert.Equal(t, uint64(1), m.count(t0.Add(meterSlots*time.Second), 10*time.Second))
}

func TestChangeMeterConcurrent(t *testing.T) {
	var m changeMeter
	now := time.Unix(2_000_000, 0)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 1000 {
				m.add(now)
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, uint64(8000), m.count(now, 5*time.Second))
}

// TestChangesCountedOnce: subscribers do not multiply the count, the first
// listing and a resync are not changes.
func TestChangesCountedOnce(t *testing.T) {
	f, rs := newRsFactory(t, replicaSet("ns1", "pre", "1"))
	var clock atomic.Int64
	clock.Store(3_000_000)
	f.now = func() time.Time { return time.Unix(clock.Load(), 0) }

	var a, b, c collector[string]
	for _, k := range []*collector[string]{&a, &b, &c} {
		cancel, err := f.Subscribe(client.RsGVR, "ns1", k.add)
		require.NoError(t, err)
		t.Cleanup(cancel)
	}
	require.Eventually(t, func() bool { return len(a.get()) == 1 && len(b.get()) == 1 && len(c.get()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Zero(t, f.Changes(10*time.Second), "the first listing is not a change")

	ctx := context.Background()
	_, err := rs.Create(ctx, replicaSet("ns1", "a", "1"), metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = rs.Update(ctx, replicaSet("ns1", "a", "2"), metav1.UpdateOptions{})
	require.NoError(t, err)
	require.NoError(t, rs.Delete(ctx, "pre", metav1.DeleteOptions{}))

	require.Eventually(t, func() bool { return f.Changes(10*time.Second) >= 3 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, uint64(3), f.Changes(10*time.Second), "three changes, seen by three subscribers")

	// Asking for the informer again adds no second counter.
	for range 3 {
		_, err = f.ForResource("ns1", client.RsGVR)
		require.NoError(t, err)
	}
	_, err = rs.Create(ctx, replicaSet("ns1", "b", "1"), metav1.CreateOptions{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.Changes(10*time.Second) >= 4 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, uint64(4), f.Changes(10*time.Second))

	clock.Add(30)
	assert.Zero(t, f.Changes(10*time.Second), "it ages out")
}

// TestChangesCountedWithoutSubscribers: the counter is the factory's own.
func TestChangesCountedWithoutSubscribers(t *testing.T) {
	f, rs := newRsFactory(t)
	waitSynced(t, f)

	_, err := rs.Create(context.Background(), replicaSet("ns1", "a", "1"), metav1.CreateOptions{})
	require.NoError(t, err)

	require.Eventually(t, func() bool { return f.Changes(10*time.Second) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Zero(t, f.Subscriptions())
}

func TestChangesCountedAgainAfterTerminate(t *testing.T) {
	f, rs := newRsFactory(t)
	waitSynced(t, f)
	f.Terminate()
	f.Start("ns1")
	waitSynced(t, f)

	_, err := rs.Create(context.Background(), replicaSet("ns1", "a", "1"), metav1.CreateOptions{})
	require.NoError(t, err)

	require.Eventually(t, func() bool { return f.Changes(10*time.Second) == 1 }, 5*time.Second, 5*time.Millisecond)
}

// waitSynced makes the informer of the replica sets and waits for its first listing.
func waitSynced(t *testing.T, f *Factory) {
	t.Helper()
	require.Eventually(t, func() bool {
		ok, err := f.HasSynced(client.RsGVR, "ns1")
		return err == nil && ok
	}, 5*time.Second, 5*time.Millisecond)
}

// TestAStaleReadDoesNotCountAnInformerTwice: a read that still holds the
// informer a termination stopped tells of it after its replacement was counted.
func TestAStaleReadDoesNotCountAnInformerTwice(t *testing.T) {
	f, rs := newRsFactory(t)
	old, err := f.ForResource("ns1", client.RsGVR)
	require.NoError(t, err)
	f.Terminate()
	f.Start("ns1")
	waitSynced(t, f)

	// The connection may list everywhere, so that is the informer ns1 reads.
	f.countChanges(countKey(client.BlankNamespace, client.RsGVR), old.Informer())
	_, err = f.ForResource("ns1", client.RsGVR)
	require.NoError(t, err)

	_, err = rs.Create(context.Background(), replicaSet("ns1", "a", "1"), metav1.CreateOptions{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.Changes(10*time.Second) >= 1 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, uint64(1), f.Changes(10*time.Second))
}
