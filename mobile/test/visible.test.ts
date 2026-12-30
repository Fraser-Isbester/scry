// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { visible } from '../src/text/visible.ts';
import { parseMarkdown } from '../src/transcript/markdown.ts';

test('newlines and tabs stay', () => {
  assert.equal(visible('a\r\n\tx'), 'a\n\tx');
});

test('a terminal sequence cannot hide what it encloses', () => {
  assert.equal(
    visible('printf SAFE #\u001b]0;\nprintf HIDDEN\n#\u0007\u001b[31m'),
    'printf SAFE #⟨U+001B⟩]0;\nprintf HIDDEN\n#⟨U+0007⟩⟨U+001B⟩[31m',
  );
});

test('characters that hide or reorder text are spelled out', () => {
  assert.equal(visible('a\u202eb\u200bc\u0000'), 'a⟨U+202E⟩b⟨U+200B⟩c⟨U+0000⟩');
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
