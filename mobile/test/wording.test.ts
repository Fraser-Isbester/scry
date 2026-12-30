// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { PendingApproval } from '../src/api/types.ts';
import { headline, unlockPrompt, warnings } from '../src/approval/wording.ts';

const base: PendingApproval = { approvalId: 'a', tool: '', summary: '', diff: '', clusters: ['prod'], reason: '', verb: '', object: '' };
const of = (over: Partial<PendingApproval>) => warnings({ ...base, ...over }).join(' ');
const listing = (line: string) =>
  `prod: 2 changes\n  1. patch deployment shop/x\n  2. ${line}\nThey run in the order of the numbers. A failure stops the later changes of its cluster.\n`;

test('a mixed set warns of what is in it', () => {
  const set = { verb: 'change', object: '2 changes' };
  assert.match(of({ ...set, summary: '2 changes on 1 cluster: 1 patch, 1 delete' }), /At least one of these changes removes/);
  assert.match(of({ ...set, diff: listing('delete pod shop/y') }), /removes/);
  assert.match(of({ ...set, summary: '2 changes: 1 patch, 1 exec' }), /command/);
  assert.match(of({ ...set, diff: listing('exec in shop/y: rm -rf /data') }), /command/);
  assert.match(of({ ...set, diff: listing('deployment shop/y: replicas 3 → 0') }), /zero/);
  assert.equal(of({ ...set, summary: '2 changes on 1 cluster: 1 patch, 1 scale', diff: listing('deployment shop/y: replicas 3 → 5') }), '');
});

test('single changes that remove, stop or run something', () => {
  assert.match(of({ verb: 'delete', object: 'pods shop/x' }), /^This removes/);
  assert.match(of({ verb: 'delete', object: 'namespaces shop', diff: 'delete namespace shop\nthis deletes everything in the namespace' }), /Everything in the namespace/);
  assert.match(of({ verb: 'exec', object: 'shop/x: ls' }), /command/);
  assert.match(of({ verb: 'scale', object: 'deployments shop/x → 0' }), /zero/);
  assert.match(of({ verb: 'patch', diff: '--- live\n+++ after\n@@ -1 +1 @@\n-  replicas: 3\n+  replicas: 0' }), /zero/);
});

test('external tools: by name, by arguments, and because nobody checked them', () => {
  for (const verb of ['force_delete', 'deletePod', 'drain-node', 'stop_vm']) assert.match(of({ verb }), /removes/);
  assert.match(of({ verb: 'manage', diff: '{\n  "action": "delete"\n}' }), /removes/);
  assert.match(of({ verb: 'manage', summary: 'run manage of the server vault' }), /another server/);
});

test('ordinary changes, and names that only sound bad, do not warn', () => {
  assert.equal(of({ verb: 'scale', object: 'deployments shop/x → 10', summary: 'deployment shop/x: replicas 3 → 10' }), '');
  assert.equal(of({ verb: 'patch', object: 'deployments kube/drain-cleaner', summary: 'patch deployment kube/drain-cleaner' }), '');
  assert.equal(of({ verb: 'apply', diff: '== role x ==\nnew object:\nrules:\n- verbs:\n  - delete' }), '');
  assert.equal(of({ verb: 'restart', object: 'deployments shop/x' }), '');
});

test('a vague verb gives way to the summary', () => {
  const summary = '3 changes on 2 clusters: 3 delete';
  assert.equal(headline({ ...base, verb: 'delete', object: '3 changes', summary }), summary);
  assert.equal(headline({ ...base, verb: 'change', object: '3 changes' }), 'change 3 changes');
  assert.equal(headline({ ...base, verb: 'patch', object: 'pods x', summary }), 'patch pods x');
});

test('the unlock prompt names the cluster where a cut cannot take it', () => {
  const p = unlockPrompt({ ...base, verb: 'exec', object: `shop/x: ${'long '.repeat(50)}` });
  assert.ok(p.title.length < 30);
  assert.equal(p.subtitle, 'on prod');
  assert.match(p.description, /^exec shop\/x[^]*\non prod$/);
  assert.match(p.sentence, /^Approve on prod: exec/);
  assert.equal(unlockPrompt({ ...base, clusters: ['a', 'b', 'c', 'd'] }).subtitle, 'on 4 clusters');
});
