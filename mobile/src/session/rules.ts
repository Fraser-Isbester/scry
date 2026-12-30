// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { Access, SessionSnapshot } from '../api/types.ts';

/**
 * Why this phone cannot send a prompt right now, or null when it can. These
 * mirror what the server enforces, so that the person learns before typing.
 */
export function promptBlock(
  session: SessionSnapshot | undefined,
  access: Access,
  live: boolean,
): string | null {
  if (!live) return 'Not connected. Prompts wait until the server is back.';
  if (access === 'viewer') return 'This phone is view only.';
  if (session === undefined) return 'This session is no longer open on the server.';
  if (session.closed || session.status === 'SESSION_STATUS_CLOSED') return 'This session is closed.';
  // Before "busy": waiting would not help here, so it is the more useful answer.
  if (session.mode !== 'AGENT_MODE_SAFETY') {
    return `This session is in ${modeName(session.mode)} mode, where changes apply without a tap. Prompt it from the desktop.`;
  }
  if (session.autoApproved.length > 0) {
    return `This session applies changes to ${session.autoApproved.join(', ')} without a tap. Prompt it from the desktop.`;
  }
  if (session.pendingApproval !== null || session.status === 'SESSION_STATUS_WAITING_APPROVAL') {
    return 'Waiting for an approval. Answer it first.';
  }
  if (session.status === 'SESSION_STATUS_RUNNING') return 'The agent is working. Wait, or stop it.';
  return null;
}

export function canStop(session: SessionSnapshot | undefined, access: Access, live: boolean): boolean {
  return (
    live &&
    access === 'operator' &&
    (session?.status === 'SESSION_STATUS_RUNNING' || session?.status === 'SESSION_STATUS_WAITING_APPROVAL')
  );
}

export function modeName(mode: SessionSnapshot['mode']): string {
  switch (mode) {
    case 'AGENT_MODE_SAFETY':
      return 'safety';
    case 'AGENT_MODE_AUTO':
      return 'auto';
    case 'AGENT_MODE_DANGER':
      return 'danger';
    default:
      return 'an unknown';
  }
}
