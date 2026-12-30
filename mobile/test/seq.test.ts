// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { compareSeq } from '../src/api/seq.ts';

test('orders by value, not by text', () => {
  assert.ok(compareSeq('9', '10') < 0);
  assert.ok(compareSeq('100', '99') > 0);
  assert.equal(compareSeq('7', '007'), 0);
  assert.equal(compareSeq('0', '000'), 0);
});

test('keeps digits a Number would lose', () => {
  assert.ok(compareSeq('18446744073709551614', '18446744073709551615') < 0);
  assert.ok(compareSeq('9007199254740993', '9007199254740992') > 0);
});
