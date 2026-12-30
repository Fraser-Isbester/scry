// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { diffCounts, diffRuns, visible } from '../src/text/visible.ts';
import { parseMarkdown } from '../src/transcript/markdown.ts';

test('terminal colours go, newlines and tabs stay', () => {
  assert.equal(visible('\u001b[31mred\u001b[0m\r\n\tx\u001b]0;title\u0007'), 'red\n\tx');
});

test('characters that hide or reorder text are spelled out', () => {
  assert.equal(visible('a\u202eb\u200bc\u0000'), 'a⟨U+202E⟩b⟨U+200B⟩c⟨U+0000⟩');
});

test('a diff keeps every line and every sign', () => {
  const diff = '--- a\n+++ b\n@@ -1,2 +1,2 @@\n name: x\n-replicas: 3\n+replicas: 0\n+paused: true\n';
  const runs = diffRuns(diff);
  assert.deepEqual(runs.map((r) => r.kind), ['remove', 'add', 'hunk', 'context', 'remove', 'add']);
  assert.equal(runs.flatMap((r) => r.lines).join('\n') + '\n', diff);
  assert.deepEqual(diffCounts(runs), { added: 2, removed: 1 });
});

test('markdown: fences, bullets, bold and code; links stay as text', () => {
  const blocks = parseMarkdown('# Top\nSee **this** `x`\n- one\n```yaml\na: **b**\n```\n[click](https://evil.example)');
  assert.deepEqual(blocks.map((b) => b.kind), ['heading', 'text', 'bullet', 'code', 'text']);
  assert.deepEqual(blocks[3], { kind: 'code', text: 'a: **b**' });
  assert.deepEqual(blocks[4], {
    kind: 'text',
    spans: [{ style: 'plain', text: '[click](https://evil.example)' }],
  });
});

test('markdown: an open fence shows as code while it streams', () => {
  assert.deepEqual(parseMarkdown('```\nkubectl'), [{ kind: 'code', text: 'kubectl' }]);
});
