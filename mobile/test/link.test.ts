// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { type Link, linkNews, linkOf } from '../src/fleet/link.ts';
import type { StreamPhase } from '../src/api/stream.ts';

const feed = (phase: StreamPhase, sessionsCurrent = false, error: string | null = null) => ({
  sessionsCurrent,
  stream: { phase, error, connection: 1, lastByteAt: null, retryAt: null },
});

test('a drop and a return are told once each, a pause not at all', () => {
  let link: Link = 'starting';
  const told: string[] = [];
  for (const f of [
    feed('connecting'),
    feed('live'),
    feed('live', true),
    feed('paused'),
    feed('connecting'),
    feed('live', true),
    feed('waiting', false, 'x'),
    feed('connecting', false, 'x'),
    feed('waiting', false, 'x'),
    feed('live'),
    feed('live', true),
    feed('stopped'),
  ]) {
    const now = linkOf(link, f);
    const news = linkNews(link, now);
    if (news) told.push(news);
    link = now;
  }
  assert.deepEqual(told, ['Disconnected. What is on screen may be out of date.', 'Connected again.']);
  assert.equal(linkOf('current', feed('stopped', false, 'no')), 'refused');
});
