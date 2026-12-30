// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package sessionlog provides an append-only JSONL event log and snapshot
// replay store for durable agent sessions.
package sessionlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// EventKind identifies the type of a durable session event.
type EventKind string

const (
	EventSessionCreated     EventKind = "session.created"
	EventSessionClosed      EventKind = "session.closed"
	EventUserPrompt         EventKind = "user.prompt"
	EventAssistantDelta     EventKind = "assistant.delta"
	EventAssistantDone      EventKind = "assistant.done"
	EventToolCall           EventKind = "tool.call"
	EventToolResult         EventKind = "tool.result"
	EventApprovalRequested  EventKind = "approval.requested"
	EventApprovalResolved   EventKind = "approval.resolved"
	EventStatusChanged      EventKind = "status.changed"
	EventSummaryUpdated     EventKind = "summary.updated"
	EventModeChanged        EventKind = "mode.changed"
	EventModelChanged       EventKind = "model.changed"
	EventAutoApproveChanged EventKind = "auto_approve.changed"
	EventNotice             EventKind = "notice"
	EventError              EventKind = "error"
)

// ErrUnknownEventKind is returned when an event carries an unrecognized kind.
var ErrUnknownEventKind = errors.New("unknown event kind")

// Valid reports whether k is a recognized EventKind.
func (k EventKind) Valid() bool {
	switch k {
	case EventSessionCreated,
		EventSessionClosed,
		EventUserPrompt,
		EventAssistantDelta,
		EventAssistantDone,
		EventToolCall,
		EventToolResult,
		EventApprovalRequested,
		EventApprovalResolved,
		EventStatusChanged,
		EventSummaryUpdated,
		EventModeChanged,
		EventModelChanged,
		EventAutoApproveChanged,
		EventNotice,
		EventError:
		return true
	default:
		return false
	}
}

// Durable reports whether appending an event of kind k should fsync the
// session log file immediately. High-frequency streaming frames skip fsync;
// durable state transitions sync to disk.
func (k EventKind) Durable() bool {
	switch k {
	case EventSessionCreated,
		EventSessionClosed,
		EventUserPrompt,
		EventAssistantDone,
		EventApprovalRequested,
		EventApprovalResolved,
		EventStatusChanged,
		EventSummaryUpdated,
		EventModeChanged,
		EventModelChanged,
		EventAutoApproveChanged,
		EventNotice,
		EventError:
		return true
	default:
		return false
	}
}

// SessionStatus is the coarse lifecycle status of an agent session.
type SessionStatus string

const (
	StatusIdle          SessionStatus = "idle"
	StatusWorking       SessionStatus = "working"
	StatusNeedsApproval SessionStatus = "needs_approval"
	StatusError         SessionStatus = "error"
)

// Event is one immutable record in a session's append-only JSONL log.
type Event struct {
	Seq       uint64          `json:"seq"`
	SessionID string          `json:"sessionId"`
	Time      time.Time       `json:"time"`
	Kind      EventKind       `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Clone returns a copy of e with an independent Payload byte slice.
func (e *Event) Clone() Event {
	cp := *e
	if cp.Payload != nil {
		cp.Payload = slices.Clone(cp.Payload)
	}

	return cp
}

// UnmarshalPayload decodes e.Payload into dst. If e.Payload is empty, dst is
// left unchanged and nil is returned.
func (e *Event) UnmarshalPayload(dst any) error {
	if len(e.Payload) == 0 {
		return nil
	}

	return json.Unmarshal(e.Payload, dst)
}

// SessionCreatedPayload is the payload for EventSessionCreated.
type SessionCreatedPayload struct {
	Title         string `json:"title,omitempty"`
	Summary       string `json:"summary,omitempty"`
	Mode          string `json:"mode,omitempty"`
	Model         string `json:"model,omitempty"`
	Runner        string `json:"runner,omitempty"`
	WritesEnabled bool   `json:"writesEnabled,omitempty"`
	Provider      string `json:"provider,omitempty"`
}

// SessionClosedPayload is the payload for EventSessionClosed.
type SessionClosedPayload struct {
	Reason string `json:"reason,omitempty"`
}

// UserPromptPayload is the payload for EventUserPrompt.
type UserPromptPayload struct {
	Text      string `json:"text"`
	PromptGen uint64 `json:"promptGen,omitempty"`
	IsEvent   bool   `json:"isEvent,omitempty"`
}

// AssistantDeltaPayload is the payload for EventAssistantDelta.
type AssistantDeltaPayload struct {
	Text   string `json:"text"`
	TurnID string `json:"turnId,omitempty"`
}

// AssistantDonePayload is the payload for EventAssistantDone.
type AssistantDonePayload struct {
	Text       string `json:"text,omitempty"`
	TurnID     string `json:"turnId,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
}

// ToolCallPayload is the payload for EventToolCall.
type ToolCallPayload struct {
	CallID string          `json:"callId"`
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// ToolResultPayload is the payload for EventToolResult.
type ToolResultPayload struct {
	CallID  string `json:"callId"`
	Name    string `json:"name,omitempty"`
	Output  string `json:"output,omitempty"`
	IsError bool   `json:"isError,omitempty"`
}

// ApprovalRequestedPayload is the payload for EventApprovalRequested.
type ApprovalRequestedPayload struct {
	ApprovalID string   `json:"approvalId"`
	Summary    string   `json:"summary"`
	Diff       string   `json:"diff,omitempty"`
	Clusters   []string `json:"clusters,omitempty"`
	CanTrust   bool     `json:"canTrust,omitempty"`
	Verb       string   `json:"verb,omitempty"`
	Object     string   `json:"object,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// ApprovalResolvedPayload is the payload for EventApprovalResolved.
type ApprovalResolvedPayload struct {
	ApprovalID string `json:"approvalId"`
	Decision   string `json:"decision"`
}

// StatusChangedPayload is the payload for EventStatusChanged.
type StatusChangedPayload struct {
	Status SessionStatus `json:"status"`
	Unread bool          `json:"unread"`
}

// SummaryUpdatedPayload is the payload for EventSummaryUpdated.
type SummaryUpdatedPayload struct {
	Summary   string `json:"summary"`
	PromptGen uint64 `json:"promptGen,omitempty"`
}

// ModeChangedPayload is the payload for EventModeChanged.
type ModeChangedPayload struct {
	Mode string `json:"mode"`
}

// ModelChangedPayload is the payload for EventModelChanged.
type ModelChangedPayload struct {
	Model string `json:"model"`
}

// AutoApprovePayload is the payload for EventAutoApproveChanged.
type AutoApprovePayload struct {
	Cluster  string `json:"cluster"`
	Approved bool   `json:"approved"`
}

// NoticePayload is the payload for EventNotice.
type NoticePayload struct {
	Level string `json:"level,omitempty"`
	Text  string `json:"text"`
}

// ErrorPayload is the payload for EventError.
type ErrorPayload struct {
	Message string `json:"message"`
	Kind    string `json:"kind,omitempty"`
}

// PendingApproval describes a pending write approval gate for a session.
type PendingApproval struct {
	ApprovalID string   `json:"approvalId"`
	Summary    string   `json:"summary"`
	Diff       string   `json:"diff,omitempty"`
	Clusters   []string `json:"clusters,omitempty"`
	CanTrust   bool     `json:"canTrust,omitempty"`
	Verb       string   `json:"verb,omitempty"`
	Object     string   `json:"object,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// Clone returns a deep copy of p.
func (p *PendingApproval) Clone() *PendingApproval {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Clusters = slices.Clone(p.Clusters)

	return &cp
}

// SessionSnapshot is the materialized state of a session reconstructed by
// folding its ordered event log.
type SessionSnapshot struct {
	ID              string           `json:"id"`
	Title           string           `json:"title,omitempty"`
	Summary         string           `json:"summary,omitempty"`
	Status          SessionStatus    `json:"status"`
	Unread          bool             `json:"unread"`
	Mode            string           `json:"mode,omitempty"`
	Model           string           `json:"model,omitempty"`
	WritesEnabled   bool             `json:"writesEnabled,omitempty"`
	Provider        string           `json:"provider,omitempty"`
	AutoApproved    []string         `json:"autoApproved,omitempty"`
	PromptCount     int              `json:"promptCount"`
	PromptGen       uint64           `json:"promptGen,omitempty"`
	PendingApproval *PendingApproval `json:"pendingApproval,omitempty"`
	Closed          bool             `json:"closed"`
	LastSeq         uint64           `json:"lastSeq"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
}

// Clone returns a deep copy of s so callers cannot alias mutable fields.
func (s *SessionSnapshot) Clone() SessionSnapshot {
	cp := *s
	cp.AutoApproved = slices.Clone(s.AutoApproved)
	cp.PendingApproval = cp.PendingApproval.Clone()

	return cp
}

// Apply folds a single event into s.
func (s *SessionSnapshot) Apply(ev *Event) error {
	if !ev.Kind.Valid() {
		return fmt.Errorf("%w: %q", ErrUnknownEventKind, ev.Kind)
	}
	if s.ID == "" {
		s.ID = ev.SessionID
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = ev.Time
	}
	s.LastSeq = ev.Seq
	s.UpdatedAt = ev.Time

	switch ev.Kind {
	case EventSessionCreated:
		return s.applyCreated(ev)
	case EventSessionClosed:
		s.Closed = true
		s.PendingApproval = nil
		s.Status = StatusIdle
		return nil
	case EventUserPrompt:
		return s.applyUserPrompt(ev)
	case EventAssistantDelta, EventAssistantDone, EventToolCall, EventToolResult, EventNotice:
		return nil
	case EventApprovalRequested:
		return s.applyApprovalRequested(ev)
	case EventApprovalResolved:
		return s.applyApprovalResolved(ev)
	case EventStatusChanged:
		return s.applyStatusChanged(ev)
	case EventSummaryUpdated:
		return s.applySummaryUpdated(ev)
	case EventModeChanged:
		return s.applyModeChanged(ev)
	case EventModelChanged:
		return s.applyModelChanged(ev)
	case EventAutoApproveChanged:
		return s.applyAutoApproveChanged(ev)
	case EventError:
		s.Status = StatusError
		s.PendingApproval = nil // The turn that asked is over.
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrUnknownEventKind, ev.Kind)
	}
}

func (s *SessionSnapshot) applyCreated(ev *Event) error {
	var p SessionCreatedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.CreatedAt = ev.Time
	s.Title = p.Title
	s.Summary = p.Summary
	s.Mode = p.Mode
	s.Model = p.Model
	s.WritesEnabled = p.WritesEnabled
	s.Provider = p.Provider
	s.Status = StatusIdle
	s.Closed = false

	return nil
}

func (s *SessionSnapshot) applyUserPrompt(ev *Event) error {
	var p UserPromptPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.PromptCount++
	if p.PromptGen > s.PromptGen {
		s.PromptGen = p.PromptGen
	}

	return nil
}

func (s *SessionSnapshot) applyApprovalRequested(ev *Event) error {
	var p ApprovalRequestedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.PendingApproval = &PendingApproval{
		ApprovalID: p.ApprovalID,
		Summary:    p.Summary,
		Diff:       p.Diff,
		Clusters:   slices.Clone(p.Clusters),
		CanTrust:   p.CanTrust,
		Verb:       p.Verb,
		Object:     p.Object,
		Reason:     p.Reason,
	}
	s.Status = StatusNeedsApproval

	return nil
}

func (s *SessionSnapshot) applyApprovalResolved(ev *Event) error {
	var p ApprovalResolvedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	if s.PendingApproval != nil && (p.ApprovalID == "" || s.PendingApproval.ApprovalID == p.ApprovalID) {
		s.PendingApproval = nil
		if s.Status == StatusNeedsApproval {
			s.Status = StatusWorking
		}
	}

	return nil
}

func (s *SessionSnapshot) applyStatusChanged(ev *Event) error {
	var p StatusChangedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.Status = p.Status
	s.Unread = p.Unread
	if p.Status == StatusIdle {
		s.PendingApproval = nil
	}

	return nil
}

func (s *SessionSnapshot) applySummaryUpdated(ev *Event) error {
	var p SummaryUpdatedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	// Ignore stale async summaries generated for an earlier prompt generation.
	if p.PromptGen == 0 || p.PromptGen >= s.PromptGen {
		s.Summary = p.Summary
		if s.Title == "" {
			s.Title = p.Summary
		}
		if p.PromptGen > s.PromptGen {
			s.PromptGen = p.PromptGen
		}
	}

	return nil
}

func (s *SessionSnapshot) applyModeChanged(ev *Event) error {
	var p ModeChangedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.Mode = p.Mode

	return nil
}

func (s *SessionSnapshot) applyModelChanged(ev *Event) error {
	var p ModelChangedPayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	s.Model = p.Model

	return nil
}

func (s *SessionSnapshot) applyAutoApproveChanged(ev *Event) error {
	var p AutoApprovePayload
	if err := ev.UnmarshalPayload(&p); err != nil {
		return fmt.Errorf("decode %s payload: %w", ev.Kind, err)
	}
	if p.Cluster == "" {
		return nil
	}
	idx := slices.Index(s.AutoApproved, p.Cluster)
	if p.Approved {
		if idx < 0 {
			s.AutoApproved = append(s.AutoApproved, p.Cluster)
			slices.Sort(s.AutoApproved)
		}
		return nil
	}
	if idx >= 0 {
		s.AutoApproved = slices.Delete(s.AutoApproved, idx, idx+1)
		if len(s.AutoApproved) == 0 {
			s.AutoApproved = nil
		}
	}

	return nil
}

// FoldEvents reconstructs a SessionSnapshot by folding an ordered event slice.
func FoldEvents(events []Event) (SessionSnapshot, error) {
	var snap SessionSnapshot
	for i := range events {
		if err := snap.Apply(&events[i]); err != nil {
			return SessionSnapshot{}, err
		}
	}

	return snap, nil
}
