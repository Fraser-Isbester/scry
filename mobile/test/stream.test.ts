// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { afterEach, beforeEach, mock, test } from 'node:test';

import { ApiError } from '../src/api/errors.ts';
import { backoffMs, deadAfterMs, ReconnectingStream, type StreamStatus } from '../src/api/stream.ts';

/** Lets promise chains run without moving the mocked clock. */
const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r));
};

interface Conn {
  signal: AbortSignal;
  send(text: string): void;
  bytes(b: Uint8Array): void;
  end(): void;
  fail(err: Error): void;
}

function setup(open?: (n: number) => Error | undefined) {
  const conns: Conn[] = [];
  const events: string[] = [];
  const statuses: StreamStatus[] = [];
  const refused: ApiError[] = [];
  let opens = 0;
  const stream = new ReconnectingStream({
    open: async (signal) => {
      opens++;
      const err = open?.(opens);
      if (err) throw err;
      let ctrl!: ReadableStreamDefaultController<Uint8Array>;
      const body = new ReadableStream<Uint8Array>({ start: (c) => void (ctrl = c) });
      conns.push({
        signal,
        send: (t) => ctrl.enqueue(new TextEncoder().encode(t)),
        bytes: (b) => ctrl.enqueue(b),
        end: () => ctrl.close(),
        fail: (e) => ctrl.error(e),
      });
      return body;
    },
    onEvent: (e, n) => events.push(`${n}:${e.data}`),
    onStatus: (s) => statuses.push(s),
    onRefused: (e) => refused.push(e),
    random: () => 1,
  });
  return { stream, conns, events, refused, opens: () => opens, phase: () => statuses.at(-1)?.phase, last: () => statuses.at(-1)! };
}

beforeEach(() => mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_000_000 }));
afterEach(() => mock.timers.reset());

test('delivers events, also when a character is split between chunks', async () => {
  const s = setup();
  s.stream.resume();
  await settle();
  assert.equal(s.phase(), 'live');
  const bytes = new TextEncoder().encode('data: é🚀\n\n');
  for (const b of bytes) s.conns[0]!.bytes(Uint8Array.of(b));
  await settle();
  assert.deepEqual(s.events, ['1:é🚀']);
  s.stream.dispose();
});

test('a dropped connection comes back after a wait', async () => {
  const s = setup();
  s.stream.resume();
  await settle();
  s.conns[0]!.end();
  await settle();
  assert.equal(s.phase(), 'waiting');
  assert.equal(s.last().retryAt, 1_001_000);
  mock.timers.tick(999);
  await settle();
  assert.equal(s.conns.length, 1);
  mock.timers.tick(1);
  await settle();
  assert.equal(s.phase(), 'live');
  assert.equal(s.last().connection, 2);
  s.stream.dispose();
});

test('waits grow while it keeps failing, and stay under half a minute', async () => {
  const s = setup(() => new Error('refused'));
  s.stream.resume();
  const waits: number[] = [];
  for (let i = 0; i < 7; i++) {
    await settle();
    const wait = s.last().retryAt! - Date.now();
    waits.push(wait);
    mock.timers.tick(wait);
  }
  assert.deepEqual(waits, [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
  assert.equal(backoffMs(3, 0), 4000);
  s.stream.dispose();
});

test('a connection that held resets the wait', async () => {
  const s = setup((n) => (n <= 4 ? new Error('refused') : undefined));
  s.stream.resume();
  for (let i = 0; i < 4; i++) {
    await settle();
    mock.timers.tick(s.last().retryAt! - Date.now());
  }
  await settle();
  assert.equal(s.phase(), 'live');
  mock.timers.tick(10_000);
  s.conns[0]!.end();
  await settle();
  assert.equal(s.last().retryAt! - Date.now(), 1000);
  s.stream.dispose();
});

test('silence is death, and pings are not silence', async () => {
  const s = setup();
  s.stream.resume();
  await settle();
  for (let i = 0; i < 5; i++) {
    mock.timers.tick(10_000);
    s.conns[0]!.send(': ping\n\n');
    await settle();
  }
  assert.equal(s.phase(), 'live');
  assert.ok(s.stream.isLive());
  mock.timers.tick(deadAfterMs);
  assert.equal(s.phase(), 'waiting');
  assert.ok(!s.stream.isLive());
  assert.ok(s.conns[0]!.signal.aborted);
  s.stream.dispose();
});

test('a slept phone does not count as live before its timers run', async () => {
  const s = setup();
  s.stream.resume();
  await settle();
  mock.timers.setTime(1_000_000 + deadAfterMs - 1);
  assert.ok(s.stream.isLive());
  mock.timers.setTime(1_000_000 + deadAfterMs);
  assert.ok(!s.stream.isLive());
  s.stream.dispose();
});

test('a refusal ends it, until someone asks again', async () => {
  const s = setup((n) => (n === 1 ? new ApiError(401, 'unauthorized', 'revoked') : undefined));
  s.stream.resume();
  await settle();
  assert.equal(s.phase(), 'stopped');
  assert.equal(s.refused.length, 1);
  mock.timers.tick(120_000);
  await settle();
  assert.equal(s.opens(), 1);
  s.stream.retryNow();
  await settle();
  assert.equal(s.phase(), 'live');
  s.stream.dispose();
});

test('coming back to the app retries a refusal, but not a revoked key or an ended stream', async () => {
  const passing = setup((n) => (n === 1 ? new ApiError(404, 'not_found', 'no such session') : undefined));
  passing.stream.resume();
  await settle();
  assert.equal(passing.phase(), 'stopped');
  passing.stream.pause();
  passing.stream.resume();
  await settle();
  assert.equal(passing.phase(), 'live');
  passing.stream.dispose();
  passing.stream.resume();
  await settle();
  assert.equal(passing.opens(), 2);

  const revoked = setup(() => new ApiError(401, 'unauthorized', 'revoked'));
  revoked.stream.resume();
  await settle();
  revoked.stream.pause();
  revoked.stream.resume();
  await settle();
  assert.equal(revoked.opens(), 1);
  assert.equal(revoked.phase(), 'stopped');
  revoked.stream.dispose();
});

test('a server error is retried', async () => {
  const s = setup((n) => (n === 1 ? new ApiError(503, 'unavailable', 'starting') : undefined));
  s.stream.resume();
  await settle();
  assert.equal(s.phase(), 'waiting');
  s.stream.dispose();
});

test('pause drops the connection and resume opens another at once', async () => {
  const s = setup();
  s.stream.resume();
  await settle();
  s.stream.pause();
  assert.equal(s.phase(), 'paused');
  assert.ok(s.conns[0]!.signal.aborted);
  // The old body may still deliver; nobody may hear it.
  s.conns[0]!.send('data: late\n\n');
  mock.timers.tick(300_000);
  await settle();
  assert.equal(s.opens(), 1);
  s.stream.resume();
  await settle();
  assert.equal(s.phase(), 'live');
  assert.deepEqual(s.events, []);
  s.stream.dispose();
  s.stream.retryNow();
  s.stream.resume();
  await settle();
  assert.equal(s.opens(), 2);
});
