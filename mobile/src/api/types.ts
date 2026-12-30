// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Wire shapes of the phone gateway: protojson of proto/scry/v1. Only what the
// app reads is declared. uint64 values arrive as decimal strings and stay
// strings; use compareSeq to order them.

export type Access = 'operator' | 'viewer';

export interface Device {
  id: string;
  name: string;
  access: Access;
  createdAt: string | null;
}

export type ClusterHealth =
  | 'CLUSTER_HEALTH_UNSPECIFIED'
  | 'CLUSTER_HEALTH_LIVE'
  | 'CLUSTER_HEALTH_STALE'
  | 'CLUSTER_HEALTH_OFFLINE'
  | 'CLUSTER_HEALTH_SYNCING';

export interface ClusterStatus {
  context: string;
  clusterName: string;
  health: ClusterHealth;
  readOnly: boolean;
  lastError: string;
  lastSync: string | null;
  serverVersion: string;
}

export interface FleetStatus {
  /** Every context the fleet was asked to hold, including ones with no status. */
  contexts: string[];
  primary: string;
  clusters: ClusterStatus[];
}

export type AgentMode =
  | 'AGENT_MODE_UNSPECIFIED'
  | 'AGENT_MODE_SAFETY'
  | 'AGENT_MODE_AUTO'
  | 'AGENT_MODE_DANGER';

export type SessionStatus =
  | 'SESSION_STATUS_UNSPECIFIED'
  | 'SESSION_STATUS_IDLE'
  | 'SESSION_STATUS_RUNNING'
  | 'SESSION_STATUS_WAITING_APPROVAL'
  | 'SESSION_STATUS_ERROR'
  | 'SESSION_STATUS_CLOSED';

export type ApprovalDecision =
  | 'APPROVAL_DECISION_UNSPECIFIED'
  | 'APPROVAL_DECISION_DENY'
  | 'APPROVAL_DECISION_APPROVE_ONCE'
  | 'APPROVAL_DECISION_APPROVE_CONTEXT';

export interface PendingApproval {
  approvalId: string;
  tool: string;
  summary: string;
  diff: string;
  clusters: string[];
  reason: string;
  verb: string;
  object: string;
}

export interface SessionSnapshot {
  sessionId: string;
  title: string;
  summary: string;
  status: SessionStatus;
  unread: boolean;
  mode: AgentMode;
  model: string;
  promptCount: number;
  pendingApproval: PendingApproval | null;
  closed: boolean;
  lastSeq: string;
  updatedAt: string | null;
  writesEnabled: boolean;
  autoApproved: string[];
}

export type TranscriptBody =
  | { kind: 'sessionCreated'; title: string }
  | { kind: 'sessionClosed'; reason: string }
  | { kind: 'userPrompt'; text: string; isEvent: boolean }
  | { kind: 'assistantDelta'; text: string; thinking: boolean }
  | { kind: 'assistantDone'; text: string; stopReason: string }
  | { kind: 'toolCall'; callId: string; name: string; argumentsJson: string }
  | { kind: 'toolResult'; callId: string; name: string; output: string; isError: boolean }
  | { kind: 'approvalRequested'; approval: PendingApproval }
  | { kind: 'approvalResolved'; approvalId: string; decision: ApprovalDecision }
  | { kind: 'statusChanged'; status: SessionStatus }
  | { kind: 'summaryUpdated'; summary: string }
  | { kind: 'modeChanged'; mode: AgentMode }
  | { kind: 'modelChanged'; model: string }
  | { kind: 'error'; message: string; code: string }
  | { kind: 'notice'; level: string; text: string }
  | { kind: 'unknown'; name: string };

export interface TranscriptEvent {
  seq: string;
  timestamp: string | null;
  body: TranscriptBody;
}
