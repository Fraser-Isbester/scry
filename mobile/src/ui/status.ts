// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { ClusterHealth, SessionStatus } from '../api/types.ts';
import type { NoteTone } from './kit.tsx';

/** Every status is a shape and a word first, and a colour last. */
export interface StatusLook {
  glyph: string;
  word: string;
  tone: NoteTone;
}

export function clusterLook(health: ClusterHealth | null): StatusLook {
  switch (health) {
    case 'CLUSTER_HEALTH_LIVE':
      return { glyph: '●', word: 'live', tone: 'sage' };
    case 'CLUSTER_HEALTH_SYNCING':
      return { glyph: '◐', word: 'syncing', tone: 'steel' };
    case 'CLUSTER_HEALTH_STALE':
      return { glyph: '▲', word: 'stale', tone: 'yellow' };
    case 'CLUSTER_HEALTH_OFFLINE':
      return { glyph: '✕', word: 'offline', tone: 'orange' };
    default:
      return { glyph: '?', word: 'not reported', tone: 'yellow' };
  }
}

export function sessionLook(status: SessionStatus): StatusLook {
  switch (status) {
    case 'SESSION_STATUS_IDLE':
      return { glyph: '○', word: 'idle', tone: 'muted' };
    case 'SESSION_STATUS_RUNNING':
      return { glyph: '◐', word: 'working', tone: 'steel' };
    case 'SESSION_STATUS_WAITING_APPROVAL':
      return { glyph: '▲', word: 'waiting for approval', tone: 'yellow' };
    case 'SESSION_STATUS_ERROR':
      return { glyph: '✕', word: 'failed', tone: 'orange' };
    case 'SESSION_STATUS_CLOSED':
      return { glyph: '■', word: 'closed', tone: 'muted' };
    default:
      return { glyph: '?', word: 'unknown', tone: 'yellow' };
  }
}
