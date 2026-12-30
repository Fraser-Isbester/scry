// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type {
  Access,
  AgentMode,
  ApprovalDecision,
  ClusterHealth,
  ClusterStatus,
  Device,
  FleetStatus,
  PendingApproval,
  SessionSnapshot,
  SessionStatus,
  TranscriptBody,
  TranscriptEvent,
} from './types.ts';

// Decoding is where a wrong shape is caught. A missing identity throws, so it
// surfaces as a protocol error. A missing or unknown enum becomes UNSPECIFIED,
// which every screen treats as "not known" and never as healthy or safe.

type Json = Record<string, unknown>;

export class DecodeError extends Error {
  override name = 'DecodeError';
}

function obj(v: unknown, what: string): Json {
  if (typeof v !== 'object' || v === null || Array.isArray(v)) {
    throw new DecodeError(`the server sent a ${what} this app cannot read`);
  }
  return v as Json;
}

const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const time = (v: unknown): string | null => (typeof v === 'string' && v !== '' ? v : null);
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
const strs = (v: unknown): string[] => list(v).filter((s): s is string => typeof s === 'string');

/** Newer encoders may send small integers as numbers; accept both. */
function seq(v: unknown): string {
  if (typeof v === 'string' && /^\d+$/.test(v)) return v;
  if (typeof v === 'number' && Number.isSafeInteger(v) && v >= 0) return String(v);
  return '0';
}

function id(v: unknown, what: string): string {
  const s = str(v);
  if (s === '') throw new DecodeError(`the server sent a ${what} without an id`);
  return s;
}

function oneOf<T extends string>(v: unknown, known: readonly T[], fallback: T): T {
  return known.includes(v as T) ? (v as T) : fallback;
}

const healths: readonly ClusterHealth[] = [
  'CLUSTER_HEALTH_LIVE',
  'CLUSTER_HEALTH_STALE',
  'CLUSTER_HEALTH_OFFLINE',
  'CLUSTER_HEALTH_SYNCING',
];
const modes: readonly AgentMode[] = ['AGENT_MODE_SAFETY', 'AGENT_MODE_AUTO', 'AGENT_MODE_DANGER'];
const statuses: readonly SessionStatus[] = [
  'SESSION_STATUS_IDLE',
  'SESSION_STATUS_RUNNING',
  'SESSION_STATUS_WAITING_APPROVAL',
  'SESSION_STATUS_ERROR',
  'SESSION_STATUS_CLOSED',
];
const decisions: readonly ApprovalDecision[] = [
  'APPROVAL_DECISION_DENY',
  'APPROVAL_DECISION_APPROVE_ONCE',
  'APPROVAL_DECISION_APPROVE_CONTEXT',
];

const mode = (v: unknown) => oneOf(v, modes, 'AGENT_MODE_UNSPECIFIED');
const status = (v: unknown) => oneOf(v, statuses, 'SESSION_STATUS_UNSPECIFIED');

export function decodeDevice(v: unknown): Device {
  const o = obj(v, 'device');
  return {
    id: id(o.id, 'device'),
    name: str(o.name),
    // Anything that is not clearly an operator gets the narrower access.
    access: oneOf<Access>(o.access, ['operator'], 'viewer'),
    createdAt: time(o.createdAt),
  };
}

export function decodeCluster(v: unknown): ClusterStatus {
  const o = obj(v, 'cluster status');
  return {
    context: id(o.context, 'cluster status'),
    clusterName: str(o.clusterName),
    health: oneOf(o.health, healths, 'CLUSTER_HEALTH_UNSPECIFIED'),
    readOnly: o.readOnly === true,
    lastError: str(o.lastError),
    lastSync: time(o.lastSync),
    serverVersion: str(o.serverVersion),
  };
}

export function decodeFleet(v: unknown): FleetStatus {
  const o = obj(v, 'fleet status');
  const selection = o.selection == null ? {} : obj(o.selection, 'fleet selection');
  return {
    contexts: strs(selection.contexts),
    primary: str(selection.primary),
    clusters: list(o.clusters).map(decodeCluster),
  };
}

export function decodeApproval(v: unknown): PendingApproval {
  const o = obj(v, 'approval');
  return {
    approvalId: id(o.approvalId, 'approval'),
    tool: str(o.tool),
    summary: str(o.summary),
    diff: str(o.diff),
    clusters: strs(o.clusters),
    reason: str(o.reason),
    verb: str(o.verb),
    object: str(o.object),
  };
}

export function decodeSession(v: unknown): SessionSnapshot {
  const o = obj(v, 'session');
  return {
    sessionId: id(o.sessionId, 'session'),
    title: str(o.title),
    summary: str(o.summary),
    status: status(o.status),
    unread: o.unread === true,
    mode: mode(o.mode),
    model: str(o.model),
    promptCount: typeof o.promptCount === 'number' ? o.promptCount : 0,
    pendingApproval: o.pendingApproval == null ? null : decodeApproval(o.pendingApproval),
    closed: o.closed === true,
    lastSeq: seq(o.lastSeq),
    updatedAt: time(o.updatedAt),
    writesEnabled: o.writesEnabled === true,
    autoApproved: strs(o.autoApproved),
  };
}

export function decodeSessions(v: unknown): SessionSnapshot[] {
  return list(obj(v, 'session list').sessions).map(decodeSession);
}

export function decodeTranscriptEvent(v: unknown): TranscriptEvent {
  const o = obj(v, 'transcript event');
  return { seq: seq(o.seq), timestamp: time(o.timestamp), body: decodeBody(o) };
}

function decodeBody(o: Json): TranscriptBody {
  // protojson emits only the oneof field that is set.
  for (const [kind, raw] of Object.entries(o)) {
    if (kind === 'seq' || kind === 'sessionId' || kind === 'timestamp' || raw == null) continue;
    const b = obj(raw, 'transcript event');
    switch (kind) {
      case 'sessionCreated':
        return { kind, title: str(b.title) };
      case 'sessionClosed':
        return { kind, reason: str(b.reason) };
      case 'userPrompt':
        return { kind, text: str(b.text), isEvent: b.isEvent === true };
      case 'assistantDelta':
        return { kind, text: str(b.text), thinking: b.thinking === true };
      case 'assistantDone':
        return { kind, text: str(b.text), stopReason: str(b.stopReason) };
      case 'toolCall':
        return { kind, callId: str(b.callId), name: str(b.name), argumentsJson: str(b.argumentsJson) };
      case 'toolResult':
        return {
          kind,
          callId: str(b.callId),
          name: str(b.name),
          output: str(b.output),
          isError: b.isError === true,
        };
      case 'approvalRequested': {
        const a = decodeApproval(b.approval);
        return {
          kind,
          approval: {
            ...a,
            verb: a.verb || str(b.verb),
            object: a.object || str(b.object),
            reason: a.reason || str(b.reason),
          },
        };
      }
      case 'approvalResolved':
        return {
          kind,
          approvalId: str(b.approvalId),
          decision: oneOf(b.decision, decisions, 'APPROVAL_DECISION_UNSPECIFIED'),
        };
      case 'statusChanged':
        return { kind, status: status(b.status) };
      case 'summaryUpdated':
        return { kind, summary: str(b.summary) };
      case 'modeChanged':
        return { kind, mode: mode(b.mode) };
      case 'modelChanged':
        return { kind, model: str(b.model) };
      case 'error':
        return { kind, message: str(b.message), code: str(b.code) };
      case 'notice':
        return { kind, level: str(b.level), text: str(b.text) };
      default:
        return { kind: 'unknown', name: kind };
    }
  }
  return { kind: 'unknown', name: 'empty event' };
}
