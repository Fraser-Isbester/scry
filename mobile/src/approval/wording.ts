// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { PendingApproval } from '../api/types.ts';
import { visible } from '../text/visible.ts';

const destructive = /^(delete|drain|evict|kill|remove|rollback|prune)/i;

export function isDestructive(a: PendingApproval): boolean {
  return destructive.test(a.verb);
}

/** "scale deployment/checkout", or the nearest thing the server gave us. */
export function headline(a: PendingApproval): string {
  const named = [a.verb, a.object].filter(Boolean).join(' ');
  return visible(named || a.summary || a.tool || 'a change the server did not describe');
}

export function clusterList(a: PendingApproval): string {
  return a.clusters.length > 0 ? a.clusters.map(visible).join(', ') : 'no cluster named';
}
