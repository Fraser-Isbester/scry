// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package fleet

import (
	"fmt"
	"strings"
)

// Purpose describes what a caller intends to do with a cluster session.
type Purpose int

const (
	// PurposeRead is a read-only operation (listing, viewing, describing, logs).
	PurposeRead Purpose = iota
	// PurposeWrite is a mutating operation (delete, scale, restart, drain, apply).
	PurposeWrite
)

// Usability is the outcome of checking whether a session can be used for a Purpose.
type Usability int

const (
	// UsableOK means the session is healthy and ready for the requested purpose.
	UsableOK Usability = iota
	// UsableWarn means the session is degraded/stale; the caller may proceed
	// with a warning (reads note staleness; writes require explicit confirmation).
	UsableWarn
	// UsableRefuse means the session cannot be used for the requested purpose.
	UsableRefuse
)

// String returns a human-readable usability state.
func (u Usability) String() string {
	switch u {
	case UsableOK:
		return "ok"
	case UsableWarn:
		return "warn"
	case UsableRefuse:
		return "refuse"
	default:
		return unknownState
	}
}

// UsabilityResult is returned by Session.Usable and Fleet.Resolve.
type UsabilityResult struct {
	State  Usability
	Reason string
}

// OK reports whether the session can be used without warning.
func (r UsabilityResult) OK() bool { return r.State == UsableOK }

// Warn reports whether the session is usable with a warning (degraded/stale).
func (r UsabilityResult) Warn() bool { return r.State == UsableWarn }

// Refused reports whether the session cannot be used.
func (r UsabilityResult) Refused() bool { return r.State == UsableRefuse }

// Usable reports whether the session can be used for purpose.
// Live and Syncing sessions with a connection and factory return UsableOK.
// Stale (degraded) sessions with a connection and factory return UsableWarn
// with a reason naming the cluster and cause.
// Offline, Connecting, or disconnected sessions return UsableRefuse.
func (s *Session) Usable(purpose Purpose) UsabilityResult {
	if s == nil {
		return UsabilityResult{State: UsableRefuse, Reason: "no cluster session"}
	}
	if s.Conn() == nil || s.Factory() == nil {
		return UsabilityResult{
			State:  UsableRefuse,
			Reason: fmt.Sprintf("cluster %q is not connected%s", s.Name(), sessionReason(s)),
		}
	}
	switch s.Health() {
	case Offline:
		return UsabilityResult{
			State:  UsableRefuse,
			Reason: fmt.Sprintf("cluster %q is unreachable%s", s.Name(), sessionReason(s)),
		}
	case Connecting:
		return UsabilityResult{
			State:  UsableRefuse,
			Reason: fmt.Sprintf("cluster %q is still connecting%s", s.Name(), sessionReason(s)),
		}
	case Stale:
		if purpose == PurposeWrite {
			return UsabilityResult{
				State:  UsableWarn,
				Reason: fmt.Sprintf("cluster %q is degraded%s; cached rows may be stale", s.Name(), sessionReason(s)),
			}
		}
		return UsabilityResult{
			State:  UsableWarn,
			Reason: fmt.Sprintf("cluster %q is degraded%s; cached data may be stale or incomplete", s.Name(), sessionReason(s)),
		}
	case Live, Syncing:
		return UsabilityResult{State: UsableOK}
	default:
		return UsabilityResult{
			State:  UsableRefuse,
			Reason: fmt.Sprintf("cluster %q is in unknown state%s", s.Name(), sessionReason(s)),
		}
	}
}

// Resolve looks up name in the fleet and evaluates its usability for purpose.
func (f *Fleet) Resolve(name ClusterName, purpose Purpose) (*Session, UsabilityResult) {
	if f == nil {
		return nil, UsabilityResult{State: UsableRefuse, Reason: "no fleet"}
	}
	s, ok := f.Get(name)
	if !ok {
		return nil, UsabilityResult{
			State:  UsableRefuse,
			Reason: fmt.Sprintf("unknown cluster %q", name),
		}
	}

	res := s.Usable(purpose)

	return s, res
}

func sessionReason(s *Session) string {
	err := s.Err()
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return ""
	}
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}

	return ": " + msg
}
