// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package workspace

import (
	"context"
	"errors"
	"slices"
	"sync"
)

const (
	defaultMaxHistory = 256
	defaultSubBuffer  = 64
)

// ErrNilContext is returned when Subscribe is called with a nil context.
var ErrNilContext = errors.New("subscribe context must not be nil")

// EventKind distinguishes full state snapshots from incremental transitions.
type EventKind uint8

const (
	// EventSnapshot carries a complete workspace state snapshot (used for
	// initial sync or slow-consumer resynchronization).
	EventSnapshot EventKind = iota + 1
	// EventDelta carries the result of a single dispatched Command.
	EventDelta
)

// String returns the canonical string name of an EventKind.
func (k EventKind) String() string {
	switch k {
	case EventSnapshot:
		return "snapshot"
	case EventDelta:
		return "delta"
	default:
		return nameUnknown
	}
}

// Event is delivered to Store subscribers on initial sync and on each state
// transition.
type Event struct {
	Kind         EventKind
	Revision     uint64
	State        State
	Command      Command
	Effects      []Effect
	Capabilities CapabilitySet
}

//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (e Event) clone() Event {
	return Event{
		Kind:         e.Kind,
		Revision:     e.Revision,
		State:        e.State.Clone(),
		Command:      e.Command,
		Effects:      slices.Clone(e.Effects),
		Capabilities: e.Capabilities.Clone(),
	}
}

type subscriber struct {
	ch chan Event
}

// Store is a thread-safe holder for a workspace State, an Env provider, bounded
// revision history, and live subscribers with non-blocking backpressure.
type Store struct {
	mu         sync.RWMutex
	state      State
	envFn      func() Env
	history    []Event
	maxHistory int
	subBuffer  int
	nextSubID  uint64
	subs       map[uint64]*subscriber
}

// StoreOption configures optional Store parameters.
type StoreOption func(*Store)

// WithMaxHistory configures how many recent delta events are retained for
// replay on Subscribe(ctx, sinceRev).
func WithMaxHistory(n int) StoreOption {
	return func(s *Store) {
		if n > 0 {
			s.maxHistory = n
		}
	}
}

// WithSubBuffer configures the per-subscriber event channel capacity.
func WithSubBuffer(n int) StoreOption {
	return func(s *Store) {
		if n > 0 {
			s.subBuffer = n
		}
	}
}

// NewStore creates a Store initialized with a deep clone of initial.
// A nil envProvider defaults to a zero Env.
//
//nolint:gocritic // Initial state is cloned immediately so callers retain ownership.
func NewStore(initial State, envProvider func() Env, opts ...StoreOption) *Store {
	s := &Store{
		state:      initial.Clone(),
		envFn:      envProvider,
		maxHistory: defaultMaxHistory,
		subBuffer:  defaultSubBuffer,
		subs:       make(map[uint64]*subscriber),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *Store) currentEnv() Env {
	if s.envFn == nil {
		return Env{}
	}
	return s.envFn()
}

// Snapshot returns an immutable deep clone of the current workspace State.
func (s *Store) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Clone()
}

// Capabilities returns the CapabilitySet for the current State and Env.
func (s *Store) Capabilities() CapabilitySet {
	env := s.currentEnv()
	s.mu.RLock()
	st := s.state.Clone()
	s.mu.RUnlock()
	return Capabilities(st, env)
}

// Dispatch validates and applies cmd to the store, updates history, and fans
// out the resulting Event to all subscribers without blocking.
func (s *Store) Dispatch(cmd Command) (State, []Effect, error) {
	env := s.currentEnv()

	s.mu.Lock()
	next, effects, err := Reduce(s.state, cmd, env)
	if err != nil {
		cur := s.state.Clone()
		s.mu.Unlock()
		return cur, nil, err
	}

	s.state = next
	caps := Capabilities(next, env)
	ev := Event{
		Kind:         EventDelta,
		Revision:     next.Revision,
		State:        next.Clone(),
		Command:      cmd,
		Effects:      slices.Clone(effects),
		Capabilities: caps,
	}

	s.history = append(s.history, ev)
	if len(s.history) > s.maxHistory {
		s.history = s.history[len(s.history)-s.maxHistory:]
	}

	s.broadcastLocked(ev)
	snap := next.Clone()
	s.mu.Unlock()

	return snap, effects, nil
}

// Subscribe returns a channel delivering workspace events starting after
// sinceRev.
//
// When sinceRev is 0, ahead of the current revision, or older than the retained
// history (or when replaying deltas would exceed the subscriber buffer),
// Subscribe delivers an initial EventSnapshot followed by live EventDelta
// updates. When sinceRev falls within retained history, Subscribe replays the
// missed EventDelta entries in order followed by live updates.
//
// The returned channel is closed when ctx is canceled.
func (s *Store) Subscribe(ctx context.Context, sinceRev uint64) (<-chan Event, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	env := s.currentEnv()

	s.mu.Lock()
	sub := &subscriber{
		ch: make(chan Event, s.subBuffer),
	}

	initialEvents := s.buildReplayLocked(sinceRev, env)
	for i := range initialEvents {
		sub.ch <- initialEvents[i]
	}

	s.nextSubID++
	id := s.nextSubID
	s.subs[id] = sub
	s.mu.Unlock()

	go func() {
		<-ctx.Done()
		s.mu.Lock()
		if existing, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(existing.ch)
		}
		s.mu.Unlock()
	}()

	return sub.ch, nil
}

func (s *Store) buildReplayLocked(sinceRev uint64, env Env) []Event {
	curRev := s.state.Revision
	if sinceRev > 0 && sinceRev == curRev {
		return nil
	}

	if sinceRev > 0 && sinceRev < curRev && len(s.history) > 0 {
		// history[0].Revision - 1 is the revision immediately before our oldest
		// retained delta; if sinceRev is at least that revision, no deltas were
		// evicted between sinceRev and curRev.
		oldestBase := s.history[0].Revision - 1
		if sinceRev >= oldestBase {
			deltas := make([]Event, 0, len(s.history))
			for i := range s.history {
				if s.history[i].Revision > sinceRev {
					deltas = append(deltas, s.history[i].clone())
				}
			}
			if len(deltas) <= s.subBuffer {
				return deltas
			}
		}
	}

	return []Event{{
		Kind:         EventSnapshot,
		Revision:     curRev,
		State:        s.state.Clone(),
		Capabilities: Capabilities(s.state, env),
	}}
}

// broadcastLocked sends ev to every active subscriber without blocking.
// If a subscriber's buffer is full, it drops the oldest buffered event and
// attempts to enqueue an EventSnapshot of the latest state so the consumer
// recovers cleanly without stalling Dispatch.
//
//nolint:gocritic // Passed by value: a snapshot the callee may keep.
func (s *Store) broadcastLocked(ev Event) {
	for _, sub := range s.subs {
		cloned := ev.clone()
		select {
		case sub.ch <- cloned:
		default:
			select {
			case <-sub.ch:
			default:
			}
			resync := Event{
				Kind:         EventSnapshot,
				Revision:     ev.Revision,
				State:        ev.State.Clone(),
				Capabilities: ev.Capabilities.Clone(),
			}
			select {
			case sub.ch <- resync:
			default:
			}
		}
	}
}
