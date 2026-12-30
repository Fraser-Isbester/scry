// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { PendingApproval, TranscriptBody, TranscriptEvent } from '../src/api/types.ts';
import { applyEvents, emptyTranscript, type TranscriptItem } from '../src/transcript/reduce.ts';

const events = (...bodies: TranscriptBody[]): TranscriptEvent[] =>
  bodies.map((body, i) => ({ seq: String(i + 1), timestamp: null, body }));
const run = (...bodies: TranscriptBody[]) => applyEvents(emptyTranscript, events(...bodies));
const strip = (items: readonly TranscriptItem[]) => items.map(({ key: _k, at: _a, ...rest }) => rest);

const delta = (text: string, thinking = false): TranscriptBody => ({ kind: 'assistantDelta', text, thinking });
const done = (text: string, stopReason = 'end_turn'): TranscriptBody => ({ kind: 'assistantDone', text, stopReason });
const call = (callId: string): TranscriptBody => ({ kind: 'toolCall', callId, name: 'get', argumentsJson: '{}' });
const result = (callId: string, isError = false): TranscriptBody => ({
  kind: 'toolResult',
  callId,
  name: 'get',
  output: `out ${callId}`,
  isError,
});
const approval = (approvalId: string): PendingApproval => ({
  approvalId,
  tool: '',
  summary: '',
  diff: '',
  clusters: ['a'],
  reason: '',
  verb: 'scale',
  object: 'deployment/x',
});
const ask = (id: string): TranscriptBody => ({ kind: 'approvalRequested', approval: approval(id) });
const idle: TranscriptBody = { kind: 'statusChanged', status: 'SESSION_STATUS_IDLE' };

test('deltas merge, and done replaces what they built', () => {
  const t = run(delta('Hel'), delta('lo'), done('Hello.'));
  assert.deepEqual(strip(t.items), [{ kind: 'assistant', text: 'Hello.', streaming: false, stopReason: 'end_turn' }]);
});

test('done only replaces the text after the last tool call', () => {
  const t = run(delta('Looking.'), call('1'), result('1'), delta('Fou'), done('Found it.'));
  assert.deepEqual(
    t.items.map((i) => (i.kind === 'assistant' ? i.text : i.kind)),
    ['Looking.', 'tool', 'Found it.'],
  );
});

test('a done without text keeps what was said', () => {
  assert.equal((run(delta('Kept'), done('')).items[0] as { text: string }).text, 'Kept');
  assert.equal(run(delta('Kept'), call('1'), result('1'), done('')).items.length, 2);
});

test('a done with no deltas before it still shows', () => {
  assert.equal(run(done('All at once')).items.length, 1);
});

test('a notice in the middle of an answer does not split it', () => {
  const t = run(delta('a'), { kind: 'notice', level: 'info', text: 'n' }, delta('b'), done('ab'));
  assert.deepEqual(t.items.map((i) => i.kind), ['assistant', 'notice']);
  assert.equal((t.items[0] as { text: string }).text, 'ab');
});

test('thinking stays apart from the answer', () => {
  const t = run(delta('hm', true), delta('m', true), delta('Yes'), done('Yes'));
  assert.deepEqual(strip(t.items), [
    { kind: 'thinking', text: 'hmm', streaming: false },
    { kind: 'assistant', text: 'Yes', streaming: false, stopReason: 'end_turn' },
  ]);
});

test('results find their call by id, in any order', () => {
  const t = run(call('1'), call('2'), result('2', true), result('1'));
  assert.deepEqual(
    t.items.map((i) => i.kind === 'tool' && [i.callId, i.state, i.output]),
    [
      ['1', 'ok', 'out 1'],
      ['2', 'error', 'out 2'],
    ],
  );
});

test('a result with no call is shown, not dropped', () => {
  assert.deepEqual(strip(run(result('9')).items), [
    { kind: 'tool', callId: '9', name: 'get', args: '', output: 'out 9', state: 'ok' },
  ]);
});

test('what was said before an approval is kept, and what follows comes after it', () => {
  const t = run(
    delta('Why.'),
    call('1'),
    ask('1'),
    { kind: 'approvalResolved', approvalId: '1', decision: 'APPROVAL_DECISION_APPROVE_ONCE' },
    result('1'),
    delta('Do'),
    done('Done.'),
  );
  assert.deepEqual(
    t.items.map((i) => (i.kind === 'assistant' ? i.text : i.kind)),
    ['Why.', 'tool', 'approval', 'Done.'],
  );
});

test('approvals take the decision the server reports', () => {
  const t = run(ask('1'), { kind: 'approvalResolved', approvalId: '1', decision: 'APPROVAL_DECISION_DENY' });
  assert.equal((t.items[0] as { outcome: string }).outcome, 'APPROVAL_DECISION_DENY');
});

test('a decision for another approval changes nothing', () => {
  const t = run(ask('1'), { kind: 'approvalResolved', approvalId: '2', decision: 'APPROVAL_DECISION_APPROVE_ONCE' });
  assert.equal((t.items[0] as { outcome: string }).outcome, 'pending');
});

test('nothing looks busy or answerable once the turn has ended', () => {
  for (const end of [idle, { kind: 'error', message: 'x', code: '' }, { kind: 'sessionClosed', reason: '' }] as TranscriptBody[]) {
    const t = run(delta('a'), call('1'), ask('1'), end);
    assert.equal((t.items[0] as { streaming: boolean }).streaming, false);
    assert.equal((t.items[1] as { state: string }).state, 'abandoned');
    assert.equal((t.items[2] as { outcome: string }).outcome, 'withdrawn');
  }
});

test('a new prompt starts a new answer', () => {
  const t = run(delta('a'), { kind: 'userPrompt', text: 'q', isEvent: false }, delta('b'));
  assert.deepEqual(t.items.map((i) => i.kind), ['assistant', 'user', 'assistant']);
});

test('replayed events change nothing, whatever the batches', () => {
  const list = events(...Array.from({ length: 12 }, (_, i) => delta(String(i % 10))), done('end'), call('1'), result('1'));
  const whole = applyEvents(emptyTranscript, list);
  let t = emptyTranscript;
  for (let i = 0; i < list.length; i++) t = applyEvents(t, list.slice(Math.max(0, i - 3), i + 1));
  assert.deepEqual(t, whole);
  assert.equal(applyEvents(whole, list), whole);
  // As text "9" > "10"; ordering by text would have dropped the later ones.
  assert.equal(whole.lastSeq, '15');
});

test('input is never modified', () => {
  const a = run(delta('a'));
  const before = structuredClone(a);
  applyEvents(a, [{ seq: '2', timestamp: null, body: delta('b') }]);
  assert.deepEqual(a, before);
});
