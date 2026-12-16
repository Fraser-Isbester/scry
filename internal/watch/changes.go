// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package watch

import (
	"sync/atomic"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"k8s.io/client-go/tools/cache"
)

// meterSlots is how many seconds a changeMeter remembers.
const meterSlots = 64

// changeMeter counts events per second over the last meterSlots seconds. It is
// lock-free: an informer's handler adds to it, and a reader never holds one
// back. A slot holds the second it counts, over the count itself, so a second
// that came round again starts from zero without anyone clearing it.
type changeMeter struct {
	slots [meterSlots]atomic.Uint64
}

func (m *changeMeter) add(now time.Time) {
	sec := uint32(now.Unix())
	s := &m.slots[sec%meterSlots]
	for {
		old := s.Load()
		next := uint64(sec)<<32 | 1
		if old>>32 == uint64(sec) {
			next = old + 1
		}
		if s.CompareAndSwap(old, next) {
			return
		}
	}
}

// count returns the events of the window that ends now, rounded up to whole
// seconds and at most meterSlots-1 of them.
func (m *changeMeter) count(now time.Time, window time.Duration) uint64 {
	n := min(int((window+time.Second-1)/time.Second), meterSlots-1)
	cur := uint32(now.Unix())
	var total uint64
	for i := range n {
		sec := cur - uint32(i)
		if v := m.slots[sec%meterSlots].Load(); v>>32 == uint64(sec) {
			total += v & 0xffffffff
		}
	}

	return total
}

// Changes returns how many changes the informers of the factory saw in the
// last window: objects added, changed or deleted after the first listing of an
// informer. Resyncs and the first listing are not changes, and one change is
// one however many subscribers wait for it.
func (f *Factory) Changes(window time.Duration) uint64 {
	return f.meter.count(f.clock(), window)
}

func (f *Factory) clock() time.Time {
	if f.now != nil {
		return f.now()
	}

	return time.Now()
}

// countChanges has the meter told of every change the informer sees, once:
// asking again for the same informer does nothing, and a new one under the
// same key (made after the old was stopped) is counted anew. Informers are told
// apart by themselves and not by the key: a read that still holds the stopped
// one must not displace its replacement, which would then be counted twice.
func (f *Factory) countChanges(key string, inf cache.SharedIndexInformer) {
	f.cmx.Lock()
	if _, ok := f.counted[inf]; ok {
		f.cmx.Unlock()
		return
	}
	if f.counted == nil {
		f.counted = make(map[cache.SharedIndexInformer]string)
	}
	f.counted[inf] = key
	f.cmx.Unlock()

	_, err := inf.AddEventHandler(cache.ResourceEventHandlerDetailedFuncs{
		AddFunc: func(_ any, initial bool) {
			if !initial {
				f.meter.add(f.clock())
			}
		},
		UpdateFunc: func(oldObj, newObj any) {
			if !sameVersion(oldObj, newObj) {
				f.meter.add(f.clock())
			}
		},
		DeleteFunc: func(any) { f.meter.add(f.clock()) },
	})
	if err != nil {
		f.cmx.Lock()
		delete(f.counted, inf)
		f.cmx.Unlock()
	}
}

// forgetCounted lets the informers of ns be counted anew: they were stopped.
func (f *Factory) forgetCounted(ns string) {
	f.cmx.Lock()
	defer f.cmx.Unlock()
	for inf, k := range f.counted {
		if len(k) > len(ns) && k[:len(ns)+1] == ns+"|" {
			delete(f.counted, inf)
		}
	}
}

func countKey(ns string, gvr *client.GVR) string { return ns + "|" + gvr.String() }
