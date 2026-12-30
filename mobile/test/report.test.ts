// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { ApiError, NoAnswerError } from '../src/api/errors.ts';
import { Attempts } from '../src/approval/attempts.ts';
import { movedOn, report } from '../src/approval/report.ts';

const timeout = async () => {
  throw new NoAnswerError('timeout');
};
const refuse = async () => {
  throw new ApiError(409, 'conflict', 'nothing is waiting');
};

test('an attempt without an answer is remembered, for that approval only', async () => {
  const a = new Attempts();
  await assert.rejects(a.track('one', timeout));
  assert.ok(a.maybeSent('one'));
  assert.ok(!a.maybeSent('two'));
  // A later refusal is about the later attempt.
  await assert.rejects(a.track('one', refuse));
  assert.ok(a.maybeSent('one'));
});

test('a refusal leaves nothing behind, and an attempt under way counts', async () => {
  const a = new Attempts();
  await assert.rejects(a.track('one', refuse));
  assert.ok(!a.maybeSent('one'));
  let finish!: () => void;
  const going = a.track('two', () => new Promise((r) => (finish = r)));
  assert.ok(a.maybeSent('two'));
  finish();
  await going;
});

test('"nothing was sent" is never said without a doubt left out', () => {
  for (const another of [true, false]) {
    assert.match(movedOn(another, null, false), /Nothing was sent from this phone/);
    for (const o of [null, { kind: 'cancelled' }, { kind: 'stale' }, { kind: 'left' }] as const) {
      assert.match(movedOn(another, o, true), /may/);
      assert.doesNotMatch(movedOn(another, o, true), /Nothing was sent/);
    }
    assert.match(movedOn(another, { kind: 'refused', reason: 'x' }, true), /refused your answer: x\. .*may have been recorded/);
  }
  assert.match(report({ kind: 'cancelled' }, true)!.text, /Nothing was sent this time\. .*may have been recorded/);
  assert.match(report(null, true)!.text, /may have been recorded/);
  assert.equal(report(null, false), null);
});
