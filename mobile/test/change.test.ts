// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { parseChange } from '../src/text/change.ts';

test('a diff keeps every line and every sign', () => {
  const diff = '--- a\n+++ b\n@@ -1,2 +1,2 @@\n name: x\n-replicas: 3\n--- x\n+replicas: 0\n+paused: true\n';
  const c = parseChange(diff);
  assert.deepEqual(c.runs.map((r) => [r.kind, r.from]), [['context', 1], ['hunk', 3], ['context', 4], ['remove', 5], ['add', 7]]);
  assert.equal(c.runs.flatMap((r) => r.lines).join('\n') + '\n', diff);
  assert.deepEqual([c.isDiff, c.added, c.removed], [true, 2, 2]);
});

test('an apply of several objects is a diff under headings', () => {
  const c = parseChange('== a ==\n--- live\n+++ after\n@@ -1 +1 @@\n-x: 1\n+x: 2\n== b ==\nno change');
  assert.deepEqual([c.isDiff, c.added, c.removed], [true, 1, 1]);
  const two = parseChange('== a ==\n--- live\n+++ after\n@@ -1 +1 @@\n-x: 1\n+x: 2\n== b ==\n--- live\n+++ after\n@@ -1 +1 @@\n-y: 1\n+y: 2');
  assert.deepEqual([two.isDiff, two.added, two.removed], [true, 2, 2]);
});

test('words, YAML and numbers are not a diff, whatever they start with', () => {
  for (const text of [
    'deployment shop/x\nspec.replicas: 3 → 5',
    'new object:\nrules:\n- apiGroups: [""]\n- verbs: [get]\n',
    '-3\n+5',
  ]) {
    const c = parseChange(text);
    assert.deepEqual([c.isDiff, c.added, c.removed], [false, 0, 0]);
    assert.ok(c.runs.every((r) => r.kind === 'context'));
  }
});

test('what the server says is told apart from what the objects hold', () => {
  const c = parseChange('== a ==\nnew object:\ndata: delete me\n== b ==\n--- live\n+++ after\n@@ -1 +1 @@\n+delete: x\nvalues change');
  assert.deepEqual(c.said, ['== a ==', 'new object:', '== b ==', 'values change']);
});
