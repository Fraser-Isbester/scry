// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError, NoAnswerError } from '../src/api/errors.ts';
import type { PendingApproval } from '../src/api/types.ts';
import { decide, type DecideDeps, type Identity } from '../src/approval/decide.ts';

const shown: PendingApproval = {
  approvalId: 'one',
  tool: 'scale',
  summary: '',
  diff: '-3\n+5',
  clusters: ['prod'],
  reason: '',
  verb: 'scale',
  object: 'deployment/x',
};
const other = { ...shown, approvalId: 'two' };

function setup(opts: { identity?: Identity; duringUnlock?: PendingApproval | null | 'stale'; fail?: Error; leaveDuringSettle?: boolean } = {}) {
  let current: PendingApproval | null | 'stale' = shown;
  const sent: string[] = [];
  let asked = 0;
  let present = true;
  const deps: DecideDeps = {
    current: () => current,
    settle: async () => {
      if (opts.leaveDuringSettle) present = false;
    },
    present: () => present,
    identify: async () => {
      asked++;
      if (opts.duringUnlock !== undefined) current = opts.duringUnlock;
      return opts.identity ?? 'confirmed';
    },
    send: async (id, d) => {
      sent.push(`${d} ${id}`);
      if (opts.fail) throw opts.fail;
    },
  };
  return { deps, sent, asked: () => asked, now: (v: typeof current) => (current = v) };
}

test('approve unlocks, then sends the id that was on screen', async () => {
  const s = setup();
  assert.deepEqual(await decide(shown, 'approve', { confirmed: false }, s.deps), { kind: 'recorded', decision: 'approve' });
  assert.deepEqual(s.sent, ['approve one']);
  assert.equal(s.asked(), 1);
});

test('deny needs no unlock', async () => {
  const s = setup();
  await decide(shown, 'deny', { confirmed: false }, s.deps);
  assert.deepEqual(s.sent, ['deny one']);
  assert.equal(s.asked(), 0);
});

test('nothing is sent when the request changed, vanished or went stale, before or during the unlock', async () => {
  const cases: [PendingApproval | null | 'stale', string][] = [
    [other, 'changed'],
    [{ ...shown, diff: '-3\n+0' }, 'changed'],
    [{ ...shown, clusters: ['prod', 'prod2'] }, 'changed'],
    [null, 'changed'],
    ['stale', 'stale'],
  ];
  for (const [value, kind] of cases) {
    const first = setup();
    first.now(value);
    assert.equal((await decide(shown, 'approve', { confirmed: false }, first.deps)).kind, kind);
    assert.equal(first.asked(), 0);

    const during = setup({ duringUnlock: value });
    assert.equal((await decide(shown, 'approve', { confirmed: false }, during.deps)).kind, kind);
    assert.deepEqual([...first.sent, ...during.sent], []);
  }
});

test('a failed unlock sends nothing; a missing one asks for confirmation', async () => {
  for (const [identity, kind] of [['cancelled', 'cancelled'], ['unavailable', 'needsConfirm']] as const) {
    const s = setup({ identity });
    assert.equal((await decide(shown, 'approve', { confirmed: false }, s.deps)).kind, kind);
    assert.deepEqual(s.sent, []);
  }
});

test('going back while the unlock or the reconnect is under way sends nothing', async () => {
  const s = setup({ leaveDuringSettle: true });
  assert.equal((await decide(shown, 'approve', { confirmed: false }, s.deps)).kind, 'left');
  assert.deepEqual(s.sent, []);
});

test('a confirmed approve is still checked against what is pending', async () => {
  const s = setup();
  s.now(other);
  assert.equal((await decide(shown, 'approve', { confirmed: true }, s.deps)).kind, 'changed');
  assert.deepEqual(s.sent, []);
});

test('a refusal and a missing answer are told apart', async () => {
  const refused = setup({ fail: new ApiError(409, 'conflict', 'approval does not match') });
  assert.deepEqual(await decide(shown, 'deny', { confirmed: false }, refused.deps), {
    kind: 'refused',
    reason: 'approval does not match',
  });
  for (const fail of [new NoAnswerError('timeout'), new ApiError(500, 'internal', 'x')]) {
    assert.equal((await decide(shown, 'deny', { confirmed: false }, setup({ fail }).deps)).kind, 'unknown');
  }
});
