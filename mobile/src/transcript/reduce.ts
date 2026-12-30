// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { compareSeq } from '../api/seq.ts';
import type { AgentMode, ApprovalDecision, PendingApproval, TranscriptEvent } from '../api/types.ts';

interface Base {
  /** Stable across updates, for list keys: the seq of the event that opened the item. */
  key: string;
  at: string | null;
}

export type TranscriptItem = Base &
  (
    | { kind: 'user'; text: string; isEvent: boolean }
    | { kind: 'assistant'; text: string; streaming: boolean; stopReason: string }
    | { kind: 'thinking'; text: string; streaming: boolean }
    | { kind: 'tool'; callId: string; name: string; args: string; output: string; state: ToolState }
    | { kind: 'approval'; approval: PendingApproval; outcome: ApprovalOutcome }
    | { kind: 'error'; text: string; code: string }
    | { kind: 'notice'; text: string; level: string }
    | { kind: 'mode'; mode: AgentMode }
    | { kind: 'model'; model: string }
    | { kind: 'closed'; reason: string }
    | { kind: 'unknown'; name: string }
  );

/** `abandoned`: the turn ended without a result ever arriving. */
export type ToolState = 'running' | 'ok' | 'error' | 'abandoned';
/** `withdrawn`: the turn ended with nobody answering. */
export type ApprovalOutcome = 'pending' | 'withdrawn' | ApprovalDecision;

export interface Transcript {
  items: readonly TranscriptItem[];
  /** Highest seq applied. Resuming a stream asks for what follows it. */
  lastSeq: string;
  /** Index of the assistant and thinking items still taking deltas. */
  assistant: number | null;
  thinking: number | null;
}

export const emptyTranscript: Transcript = { items: [], lastSeq: '0', assistant: null, thinking: null };

/**
 * Applies events in order. A seq at or below the last one applied is a replay
 * and changes nothing. Takes a batch so that replaying a long session copies
 * the list once, not once per delta.
 */
export function applyEvents(prev: Transcript, events: readonly TranscriptEvent[]): Transcript {
  const next = { ...prev, items: prev.items.slice() };
  let changed = false;
  for (const event of events) {
    if (compareSeq(event.seq, next.lastSeq) <= 0) continue;
    next.lastSeq = event.seq;
    apply(next, event);
    changed = true;
  }
  return changed ? next : prev;
}

type Draft = Omit<Transcript, 'items'> & { items: TranscriptItem[] };

function apply(t: Draft, { seq, timestamp, body }: TranscriptEvent): void {
  const base = { key: seq, at: timestamp };
  switch (body.kind) {
    case 'userPrompt':
      closeSegment(t);
      t.items.push({ ...base, kind: 'user', text: body.text, isEvent: body.isEvent });
      return;

    case 'assistantDelta':
      if (body.thinking) {
        const open = at(t, t.thinking, 'thinking');
        if (open) {
          t.items[t.thinking!] = { ...open, text: open.text + body.text };
        } else {
          t.thinking = t.items.push({ ...base, kind: 'thinking', text: body.text, streaming: true }) - 1;
        }
        return;
      }
      closeThinking(t);
      appendAssistant(t, base, body.text);
      return;

    case 'assistantDone': {
      closeThinking(t);
      // The server's text covers only what followed the last tool call, which
      // is exactly the open item. With none open and no text, the turn ended
      // on a tool call and there is nothing to replace.
      const open = at(t, t.assistant, 'assistant');
      if (open) {
        t.items[t.assistant!] = {
          ...open,
          text: body.text || open.text,
          streaming: false,
          stopReason: body.stopReason,
        };
      } else if (body.text !== '') {
        t.items.push({ ...base, kind: 'assistant', text: body.text, streaming: false, stopReason: body.stopReason });
      }
      t.assistant = null;
      return;
    }

    case 'toolCall':
      closeSegment(t);
      t.items.push({
        ...base,
        kind: 'tool',
        callId: body.callId,
        name: body.name,
        args: body.argumentsJson,
        output: '',
        state: 'running',
      });
      return;

    case 'toolResult': {
      const state = body.isError ? 'error' : 'ok';
      const i = findLast(t, (it) => it.kind === 'tool' && it.callId === body.callId && it.state === 'running');
      const open = at(t, i, 'tool');
      if (open) {
        t.items[i!] = { ...open, name: open.name || body.name, output: body.output, state };
      } else {
        closeSegment(t);
        t.items.push({
          ...base,
          kind: 'tool',
          callId: body.callId,
          name: body.name,
          args: '',
          output: body.output,
          state,
        });
      }
      return;
    }

    case 'approvalRequested':
      // What led up to the question must survive the answer that follows it.
      closeSegment(t);
      withdrawApprovals(t);
      t.items.push({ ...base, kind: 'approval', approval: body.approval, outcome: 'pending' });
      return;

    case 'approvalResolved': {
      const i = findLast(t, (it) => it.kind === 'approval' && it.approval.approvalId === body.approvalId);
      const open = at(t, i, 'approval');
      if (open) t.items[i!] = { ...open, outcome: body.decision };
      return;
    }

    case 'statusChanged':
      if (body.status === 'SESSION_STATUS_IDLE' || body.status === 'SESSION_STATUS_CLOSED') endTurn(t);
      return;

    case 'error':
      endTurn(t);
      t.items.push({ ...base, kind: 'error', text: body.message, code: body.code });
      return;

    case 'notice':
      // Does not close the open text: a notice can land in the middle of an
      // answer, and assistantDone will replace that answer as a whole.
      t.items.push({ ...base, kind: 'notice', text: body.text, level: body.level });
      return;

    case 'sessionClosed':
      endTurn(t);
      t.items.push({ ...base, kind: 'closed', reason: body.reason });
      return;

    case 'modeChanged':
      t.items.push({ ...base, kind: 'mode', mode: body.mode });
      return;

    case 'modelChanged':
      t.items.push({ ...base, kind: 'model', model: body.model });
      return;

    case 'unknown':
      t.items.push({ ...base, kind: 'unknown', name: body.name });
      return;

    case 'sessionCreated':
    case 'summaryUpdated':
      // The header shows both, from the session snapshot.
      return;
  }
}

function at<K extends TranscriptItem['kind']>(
  t: Draft,
  i: number | null,
  kind: K,
): Extract<TranscriptItem, { kind: K }> | null {
  const it = i === null ? undefined : t.items[i];
  return it?.kind === kind ? (it as Extract<TranscriptItem, { kind: K }>) : null;
}

function findLast(t: Draft, match: (it: TranscriptItem) => boolean): number | null {
  for (let i = t.items.length - 1; i >= 0; i--) {
    if (match(t.items[i]!)) return i;
  }
  return null;
}

function appendAssistant(t: Draft, base: Base, text: string): void {
  const open = at(t, t.assistant, 'assistant');
  if (open) {
    t.items[t.assistant!] = { ...open, text: open.text + text };
    return;
  }
  t.assistant = t.items.push({ ...base, kind: 'assistant', text, streaming: true, stopReason: '' }) - 1;
}

function closeThinking(t: Draft): void {
  const open = at(t, t.thinking, 'thinking');
  if (open) t.items[t.thinking!] = { ...open, streaming: false };
  t.thinking = null;
}

function closeSegment(t: Draft): void {
  closeThinking(t);
  const open = at(t, t.assistant, 'assistant');
  if (open) t.items[t.assistant!] = { ...open, streaming: false };
  t.assistant = null;
}

function withdrawApprovals(t: Draft): void {
  t.items.forEach((it, i) => {
    if (it.kind === 'approval' && it.outcome === 'pending') t.items[i] = { ...it, outcome: 'withdrawn' };
  });
}

/** Nothing may keep looking busy, or answerable, once the turn is over. */
function endTurn(t: Draft): void {
  closeSegment(t);
  withdrawApprovals(t);
  t.items.forEach((it, i) => {
    if (it.kind === 'tool' && it.state === 'running') t.items[i] = { ...it, state: 'abandoned' };
  });
}
