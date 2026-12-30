// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { Decision } from '../api/client.ts';
import { ApiError, messageOf } from '../api/errors.ts';
import type { PendingApproval } from '../api/types.ts';

/** Who the phone says is holding it. `unavailable`: the phone has no lock set up. */
export type Identity = 'confirmed' | 'cancelled' | 'unavailable';

export type Outcome =
  /** The server recorded this decision. */
  | { kind: 'recorded'; decision: Decision }
  /** The phone cannot check who is holding it; ask the person to confirm instead. */
  | { kind: 'needsConfirm' }
  | { kind: 'cancelled' }
  /** The person went away from the request before it could be sent. */
  | { kind: 'left' }
  | { kind: 'stale' }
  /** Something else is pending now, or nothing is. */
  | { kind: 'changed'; now: PendingApproval | null }
  | { kind: 'refused'; reason: string }
  /** Sent, but no answer came back. It may have been applied. */
  | { kind: 'unknown'; reason: string };

export interface DecideDeps {
  /** What the server last said is pending, or 'stale' when the connection is not live. */
  current(): PendingApproval | null | 'stale';
  /**
   * Resolves when the connection is live again, or after a short wait. The
   * system's own unlock screen can push the app into the background, which
   * drops the connection through no fault of the person.
   */
  settle(): Promise<void>;
  identify(): Promise<Identity>;
  /**
   * Whether the person is still on the screen that asked. Unlocking and
   * reconnecting take long enough to go back, and going back is a no.
   */
  present(): boolean;
  send(approvalId: string, decision: Decision): Promise<void>;
}

/**
 * The one path by which this app answers an approval. `shown` is the request
 * the person was looking at, and the only one that can be answered: what is
 * pending is compared with it before the unlock prompt and again after.
 */
export async function decide(
  shown: PendingApproval,
  decision: Decision,
  opts: { confirmed: boolean },
  deps: DecideDeps,
): Promise<Outcome> {
  const before = check(shown, deps.current());
  if (before) return before;

  if (decision === 'approve' && !opts.confirmed) {
    const identity = await deps.identify();
    if (identity === 'cancelled') return { kind: 'cancelled' };
    if (identity === 'unavailable') return { kind: 'needsConfirm' };
    await deps.settle();
    if (!deps.present()) return { kind: 'left' };
    const after = check(shown, deps.current());
    if (after) return after;
  }

  try {
    await deps.send(shown.approvalId, decision);
    return { kind: 'recorded', decision };
  } catch (err) {
    if (err instanceof ApiError && err.status < 500) return { kind: 'refused', reason: err.message };
    return { kind: 'unknown', reason: messageOf(err) };
  }
}

function check(shown: PendingApproval, current: PendingApproval | null | 'stale'): Outcome | null {
  if (current === 'stale') return { kind: 'stale' };
  if (current === null || !sameApproval(shown, current)) return { kind: 'changed', now: current };
  return null;
}

/** Same id is not enough: the text the person read must be the text that is pending. */
export function sameApproval(a: PendingApproval, b: PendingApproval): boolean {
  return (
    a.approvalId === b.approvalId &&
    a.tool === b.tool &&
    a.summary === b.summary &&
    a.diff === b.diff &&
    a.reason === b.reason &&
    a.verb === b.verb &&
    a.object === b.object &&
    a.clusters.length === b.clusters.length &&
    a.clusters.every((c, i) => c === b.clusters[i])
  );
}
