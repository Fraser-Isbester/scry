// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { decodeSession } from '../src/api/decode.ts';
import { canStop, promptBlock } from '../src/session/rules.ts';

const session = (over: object = {}) =>
  decodeSession({ sessionId: 's', mode: 'AGENT_MODE_SAFETY', status: 'SESSION_STATUS_IDLE', ...over });

test('an idle safety session takes a prompt', () => {
  assert.equal(promptBlock(session(), 'operator', true), null);
  assert.equal(promptBlock(session({ status: 'SESSION_STATUS_ERROR' }), 'operator', true), null);
});

test('every rule of the server has its reason', () => {
  const cases: [string | null, RegExp][] = [
    [promptBlock(session(), 'operator', false), /Not connected/],
    [promptBlock(session(), 'viewer', true), /view only/],
    [promptBlock(undefined, 'operator', true), /no longer open/],
    [promptBlock(session({ status: 'SESSION_STATUS_CLOSED' }), 'operator', true), /closed/],
    [promptBlock(session({ status: 'SESSION_STATUS_RUNNING' }), 'operator', true), /working/],
    [promptBlock(session({ status: 'SESSION_STATUS_WAITING_APPROVAL' }), 'operator', true), /approval/],
    [promptBlock(session({ mode: 'AGENT_MODE_AUTO' }), 'operator', true), /auto mode/],
    [promptBlock(session({ mode: 'AGENT_MODE_NEW' }), 'operator', true), /unknown mode/],
    [promptBlock(session({ autoApproved: ['prod'] }), 'operator', true), /prod/],
  ];
  for (const [got, want] of cases) assert.match(got ?? 'null', want);
});

test('stop is offered only when there is something to stop and it can be asked', () => {
  const running = session({ status: 'SESSION_STATUS_RUNNING' });
  assert.ok(canStop(running, 'operator', true));
  assert.ok(!canStop(running, 'viewer', true));
  assert.ok(!canStop(running, 'operator', false));
  assert.ok(!canStop(session(), 'operator', true));
});
