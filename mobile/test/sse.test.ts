// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { SseParser } from '../src/api/sse.ts';

const all = (...chunks: string[]) => {
  const p = new SseParser();
  return chunks.flatMap((c) => p.feed(c));
};

test('reads an event', () => {
  assert.deepEqual(all('event: fleet\ndata: {"a":1}\n\n'), [{ event: 'fleet', data: '{"a":1}' }]);
});

test('gives the same events wherever the chunks are cut', () => {
  for (const eol of ['\n', '\r\n', '\r']) {
    const text = `: ping\n\nevent: a\ndata: one\ndata: two\n\ndata:three\n\n: x\n`.replaceAll('\n', eol) + eol;
    const want = [
      { event: 'a', data: 'one\ntwo' },
      { event: 'message', data: 'three' },
    ];
    assert.deepEqual(all(...text), want, `one character at a time, ${JSON.stringify(eol)}`);
    for (let i = 0; i <= text.length; i++) {
      assert.deepEqual(all(text.slice(0, i), text.slice(i)), want, `cut at ${i}, ${JSON.stringify(eol)}`);
    }
  }
});

test('comments, unknown fields and events without data produce nothing', () => {
  assert.deepEqual(all(': ping\n\n', 'id: 4\nretry: 10\n\n', 'event: fleet\n\n'), []);
});

test('an event name does not leak into the next event', () => {
  assert.deepEqual(all('event: a\n\ndata: x\n\n'), [{ event: 'message', data: 'x' }]);
});

test('an unfinished event is held, not delivered', () => {
  assert.deepEqual(all('data: x\n'), []);
});

test('strips one leading space and a byte order mark, keeps the rest', () => {
  assert.deepEqual(all('\ufeffdata:  x: y\n\n'), [{ event: 'message', data: ' x: y' }]);
});
