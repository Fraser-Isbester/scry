// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { Feed } from '../state/fleet-feed.ts';

export type Link = 'starting' | 'current' | 'lost' | 'refused';

/**
 * The connection as a person would tell it. Reconnecting after a pause, and
 * the flapping between "waiting" and "connecting", are not news.
 */
export function linkOf(before: Link, feed: Pick<Feed, 'stream' | 'sessionsCurrent'>): Link {
  if (feed.sessionsCurrent) return 'current';
  if (feed.stream.phase === 'waiting') return 'lost';
  // Without an error it was ended from here, by unpairing.
  if (feed.stream.phase === 'stopped' && feed.stream.error !== null) return 'refused';
  return before;
}

export function linkNews(before: Link, now: Link): string | null {
  if (before === now) return null;
  switch (now) {
    case 'lost':
      return 'Disconnected. What is on screen may be out of date.';
    case 'refused':
      return 'The server refused the connection.';
    case 'current':
      return before === 'starting' ? null : 'Connected again.';
    default:
      return null;
  }
}
