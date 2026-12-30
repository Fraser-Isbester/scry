// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { ScryClient } from '../api/client.ts';
import { decodeFleet, decodeSessions } from '../api/decode.ts';
import { ReconnectingStream, type StreamStatus } from '../api/stream.ts';
import type { FleetStatus, PendingApproval, SessionSnapshot } from '../api/types.ts';

export interface Feed {
  stream: StreamStatus;
  fleet: FleetStatus | null;
  sessions: SessionSnapshot[] | null;
  /**
   * Whether each came over the connection that is open now. After a drop the
   * old data stays on screen, but only as old data.
   */
  fleetCurrent: boolean;
  sessionsCurrent: boolean;
}

/** The one live source of fleet health and open sessions, for every screen. */
export class FleetFeed {
  private readonly stream: ReconnectingStream;
  private readonly listeners = new Set<() => void>();
  private fleetFrom = 0;
  private sessionsFrom = 0;
  private feed: Feed = {
    stream: { phase: 'paused', connection: 0, lastByteAt: null, retryAt: null, error: null },
    fleet: null,
    sessions: null,
    fleetCurrent: false,
    sessionsCurrent: false,
  };

  constructor(client: Pick<ScryClient, 'openEvents'>, onUnauthorized: () => void) {
    this.stream = new ReconnectingStream({
      open: (signal) => client.openEvents(signal),
      onEvent: ({ event, data }, connection) => {
        if (event === 'fleet') {
          this.fleetFrom = connection;
          this.set({ fleet: decodeFleet(JSON.parse(data)) });
        } else if (event === 'sessions') {
          this.sessionsFrom = connection;
          this.set({ sessions: decodeSessions(JSON.parse(data)) });
        }
      },
      onStatus: (stream) => this.set({ stream }),
      onRefused: (err) => {
        if (err.status === 401) onUnauthorized();
      },
    });
  }

  readonly subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  readonly get = (): Feed => this.feed;

  resume(): void {
    this.stream.resume();
  }
  pause(): void {
    this.stream.pause();
  }
  retryNow(): void {
    this.stream.retryNow();
  }
  dispose(): void {
    this.stream.dispose();
  }

  /** What the server says is pending in a session, or 'stale' if we cannot know. */
  pending(sessionId: string): PendingApproval | null | 'stale' {
    if (!this.feed.sessionsCurrent || !this.stream.isLive()) return 'stale';
    return this.feed.sessions?.find((s) => s.sessionId === sessionId)?.pendingApproval ?? null;
  }

  /** Waits for the session list to be current, for at most `ms`. */
  settle(ms: number): Promise<void> {
    const current = () => this.feed.sessionsCurrent && this.stream.isLive();
    if (current()) return Promise.resolve();
    this.retryNow();
    return new Promise((resolve) => {
      const done = () => {
        clearTimeout(timer);
        unsubscribe();
        resolve();
      };
      const timer = setTimeout(done, ms);
      const unsubscribe = this.subscribe(() => {
        if (current()) done();
      });
    });
  }

  private set(patch: Partial<Feed>): void {
    const next = { ...this.feed, ...patch };
    const { phase, connection } = next.stream;
    next.fleetCurrent = phase === 'live' && this.fleetFrom === connection;
    next.sessionsCurrent = phase === 'live' && this.sessionsFrom === connection;
    this.feed = next;
    for (const listener of [...this.listeners]) listener();
  }
}
