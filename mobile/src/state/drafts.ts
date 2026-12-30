// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

export interface Draft {
  text: string;
  error: string | null;
}

// Hands a prompt from the new-session screen to the session it created when
// the session exists but the prompt did not go through, so nothing typed is lost.
const drafts = new Map<string, Draft>();

export function leaveDraft(sessionId: string, draft: Draft): void {
  drafts.set(sessionId, draft);
}

export function takeDraft(sessionId: string): Draft | undefined {
  const draft = drafts.get(sessionId);
  drafts.delete(sessionId);
  return draft;
}
