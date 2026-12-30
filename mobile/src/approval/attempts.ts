// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { ApiError } from '../api/errors.ts';

/**
 * Remembers which approvals an answer may have reached the server for. It
 * outlives the screen, so that coming back to a request after a timeout cannot
 * lead to "nothing was sent from this phone".
 */
export class Attempts {
  private readonly open = new Set<string>();

  maybeSent(approvalId: string): boolean {
    return this.open.has(approvalId);
  }

  async track(approvalId: string, send: () => Promise<void>): Promise<void> {
    const earlier = this.open.has(approvalId);
    // Before the request leaves, not after: the screen may be gone by then.
    this.open.add(approvalId);
    try {
      await send();
    } catch (err) {
      // A refusal settles this attempt, but says nothing about an earlier one.
      if (!earlier && err instanceof ApiError && err.status < 500) this.open.delete(approvalId);
      throw err;
    }
  }
}

export const attempts = new Attempts();
