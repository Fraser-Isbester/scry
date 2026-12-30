// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { ApiError, messageOf } from './errors.ts';
import { type SseEvent, SseParser } from './sse.ts';

/** The gateway pings every 10 s, so this is two missed pings and some slack. */
export const deadAfterMs = 25_000;
const baseDelayMs = 1_000;
const maxDelayMs = 30_000;
/** A connection must hold this long before the next failure backs off from the start. */
const steadyAfterMs = 10_000;

export type StreamPhase = 'connecting' | 'live' | 'waiting' | 'paused' | 'stopped';

export interface StreamStatus {
  phase: StreamPhase;
  /** Counts connections, so data can be tied to the connection that brought it. */
  connection: number;
  /** When bytes last arrived on any connection; null before the first. */
  lastByteAt: number | null;
  /** When the next attempt is due, while waiting. */
  retryAt: number | null;
  error: string | null;
}

export interface StreamDeps {
  open(signal: AbortSignal): Promise<ReadableStream<Uint8Array>>;
  onEvent(event: SseEvent, connection: number): void;
  onStatus(status: StreamStatus): void;
  /** The server refused in a way that retrying cannot fix. */
  onRefused(err: ApiError): void;
  now?: () => number;
  random?: () => number;
}

export function backoffMs(attempt: number, random: number): number {
  const ceiling = Math.min(maxDelayMs, baseDelayMs * 2 ** Math.min(attempt, 10));
  return ceiling / 2 + (ceiling / 2) * random;
}

/**
 * Keeps one SSE connection open: reconnects with backoff, gives up on a
 * refusal, and treats silence as death, because a phone that changed networks
 * holds a socket that never reports an error.
 */
export class ReconnectingStream {
  private readonly deps: StreamDeps;
  private readonly now: () => number;
  private readonly random: () => number;
  // Every connect and teardown takes a new generation. Late callbacks of an
  // older one are ignored, so an abort that a platform reports slowly, or
  // never, cannot disturb the connection that replaced it.
  private generation = 0;
  private abort: AbortController | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private attempt = 0;
  private liveSince: number | null = null;
  private disposed = false;
  /** The key itself was refused, so only a person can decide to try again. */
  private unauthorized = false;
  private status: StreamStatus = {
    phase: 'paused',
    connection: 0,
    lastByteAt: null,
    retryAt: null,
    error: null,
  };

  constructor(deps: StreamDeps) {
    this.deps = deps;
    this.now = deps.now ?? Date.now;
    this.random = deps.random ?? Math.random;
  }

  /**
   * Starts, or comes back from pause. Harmless when already running. A refusal
   * gets another try too: a proxy or a restarting server can answer a passing
   * 404, and coming back to the app is when to find out. Not after a 401.
   */
  resume(): void {
    if (this.disposed || this.unauthorized) return;
    if (this.status.phase !== 'paused' && this.status.phase !== 'stopped') return;
    this.attempt = 0;
    void this.connect();
  }

  /** Skips what is left of a backoff, or tries again after a refusal. */
  retryNow(): void {
    if (this.disposed || (this.status.phase !== 'waiting' && this.status.phase !== 'stopped')) return;
    void this.connect();
  }

  pause(): void {
    if (this.status.phase === 'stopped' || this.status.phase === 'paused') return;
    this.teardown();
    this.set({ phase: 'paused', retryAt: null, error: null });
  }

  /** Ends the stream for good. */
  dispose(): void {
    this.disposed = true;
    this.teardown();
    this.set({ phase: 'stopped', retryAt: null });
  }

  /**
   * Whether bytes are arriving right now. Timers freeze while a phone sleeps,
   * so the clock is checked here as well as by the watchdog.
   */
  isLive(): boolean {
    const { phase, lastByteAt } = this.status;
    return phase === 'live' && lastByteAt !== null && this.now() - lastByteAt < deadAfterMs;
  }

  private set(patch: Partial<StreamStatus>): void {
    this.status = { ...this.status, ...patch };
    this.deps.onStatus(this.status);
  }

  private teardown(): void {
    this.generation++;
    this.clearTimer();
    const abort = this.abort;
    this.abort = null;
    this.liveSince = null;
    abort?.abort();
  }

  private clearTimer(): void {
    if (this.timer !== null) clearTimeout(this.timer);
    this.timer = null;
  }

  private watch(generation: number): void {
    this.clearTimer();
    this.timer = setTimeout(() => {
      this.lost(generation, `nothing heard for ${deadAfterMs / 1000} s`);
    }, deadAfterMs);
  }

  private async connect(): Promise<void> {
    this.teardown();
    const generation = this.generation;
    const abort = new AbortController();
    this.abort = abort;
    this.set({ phase: 'connecting', retryAt: null });
    this.watch(generation);

    try {
      const body = await this.deps.open(abort.signal);
      if (generation !== this.generation) return;

      this.unauthorized = false;
      this.liveSince = this.now();
      const connection = this.status.connection + 1;
      this.set({ phase: 'live', connection, lastByteAt: this.liveSince, error: null });
      this.watch(generation);

      const reader = body.getReader();
      const decoder = new TextDecoder();
      const parser = new SseParser();
      for (;;) {
        const { done, value } = await reader.read();
        if (generation !== this.generation) return;
        if (done) break;
        this.status = { ...this.status, lastByteAt: this.now() };
        this.watch(generation);
        for (const event of parser.feed(decoder.decode(value, { stream: true }))) {
          this.deps.onEvent(event, connection);
          // Handling an event may have stopped or replaced this connection.
          if (generation !== this.generation) return;
        }
      }
      this.lost(generation, 'the server closed the connection');
    } catch (err) {
      if (generation !== this.generation) return;
      if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 429) {
        this.teardown();
        this.unauthorized = err.status === 401;
        this.set({ phase: 'stopped', retryAt: null, error: err.message });
        this.deps.onRefused(err);
        return;
      }
      this.lost(generation, messageOf(err));
    }
  }

  private lost(generation: number, error: string): void {
    if (generation !== this.generation) return;
    if (this.liveSince !== null && this.now() - this.liveSince >= steadyAfterMs) this.attempt = 0;
    this.teardown();
    const delay = backoffMs(this.attempt++, this.random());
    this.set({ phase: 'waiting', retryAt: this.now() + delay, error });
    this.timer = setTimeout(() => void this.connect(), delay);
  }
}
