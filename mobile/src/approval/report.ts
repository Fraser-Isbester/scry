// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { visible } from '../text/visible.ts';
import type { Outcome } from './decide.ts';

export interface Report {
  tone: 'sage' | 'yellow' | 'orange' | 'muted';
  text: string;
}

const earlier = 'An earlier answer from this phone got no clear reply and may have been recorded.';

/**
 * What became of an answer, without claiming more than is known. `maybeSent`:
 * some attempt for this request, now or before, may have reached the server.
 */
export function report(outcome: Outcome | null, maybeSent: boolean): Report | null {
  const nothing = maybeSent ? `Nothing was sent this time. ${earlier}` : 'Nothing was sent.';
  switch (outcome?.kind) {
    case undefined:
      return maybeSent ? { tone: 'orange', text: earlier } : null;
    case 'recorded':
      return {
        tone: 'sage',
        text: outcome.decision === 'approve' ? 'Approved. The server recorded it.' : 'Denied. The server recorded it.',
      };
    case 'cancelled':
      return { tone: maybeSent ? 'orange' : 'muted', text: `Not approved: the unlock did not go through. ${nothing}` };
    case 'left':
      return { tone: 'yellow', text: `You left this screen before the answer went out. ${nothing}` };
    case 'stale':
      return { tone: 'yellow', text: `The connection dropped before this could be sent. ${nothing}` };
    case 'refused':
      return {
        tone: 'orange',
        text: `Not recorded. ${visible(outcome.reason)}${maybeSent ? `. ${earlier}` : ''}`,
      };
    case 'unknown':
      return {
        tone: 'orange',
        text: `No clear answer came back (${visible(outcome.reason)}). It may or may not have been recorded. If it is still listed here once connected, it was not.`,
      };
    default:
      return null;
  }
}

/** Explains a request that is gone, or replaced by another. */
export function movedOn(another: boolean, outcome: Outcome | null, maybeSent: boolean): string {
  if (outcome?.kind !== 'refused' && (maybeSent || outcome?.kind === 'unknown')) {
    return another
      ? 'Your answer may have been recorded, but no clear reply came back. Something else is waiting now.'
      : 'This request is no longer waiting. Your answer may be the reason, but no clear reply came back; the conversation shows what was recorded.';
  }
  const how = another
    ? 'The request changed while you were looking at it.'
    : 'This request is no longer waiting: it was answered somewhere else or withdrawn.';
  if (outcome?.kind !== 'refused') return `${how} Nothing was sent from this phone.`;
  const refused = `The server refused your answer: ${visible(outcome.reason)}.`;
  return maybeSent ? `This request is no longer waiting. ${refused} ${earlier}` : `${how} ${refused}`;
}
