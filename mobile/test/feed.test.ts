// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { clusterRows, fleetTally, statusOf } from '../src/fleet/rows.ts';
import { decodeFleet, decodeSession } from '../src/api/decode.ts';
import { FleetFeed } from '../src/state/fleet-feed.ts';

const tick = () => new Promise((r) => setTimeout(r, 5));
const approval = { approvalId: 'a1', clusters: ['prod'], verb: 'scale', object: 'x' };
const sessions = `event: sessions\ndata: ${JSON.stringify({ sessions: [{ sessionId: 's1', pendingApproval: approval }] })}\n\n`;
const fleet = `event: fleet\ndata: ${JSON.stringify({ revision: '1', selection: { contexts: ['prod'] }, clusters: [] })}\n\n`;

test('old data stays, but only counts as current on the connection that sent it', async () => {
  const conns: ReadableStreamDefaultController<Uint8Array>[] = [];
  const feed = new FleetFeed(
    { openEvents: async () => new ReadableStream({ start: (c) => void conns.push(c) }) },
    () => assert.fail('no 401 here'),
  );
  const send = (n: number, t: string) => conns[n]!.enqueue(new TextEncoder().encode(t));

  feed.resume();
  await tick();
  assert.equal(feed.get().sessions, null);
  assert.equal(feed.pending('s1'), 'stale');

  send(0, fleet + sessions);
  await tick();
  assert.ok(feed.get().sessionsCurrent && feed.get().fleetCurrent);
  assert.equal((feed.pending('s1') as { approvalId: string }).approvalId, 'a1');
  assert.equal(feed.pending('s2'), null);

  conns[0]!.close();
  await tick();
  assert.equal(feed.get().sessions?.length, 1);
  assert.equal(feed.get().sessionsCurrent, false);
  assert.equal(feed.pending('s1'), 'stale');

  // settle() skips the backoff, and waits for the list, not just the socket.
  let settled = false;
  const wait = feed.settle(2000).then(() => (settled = true));
  await tick();
  assert.equal(feed.get().stream.phase, 'live');
  assert.equal(settled, false);
  assert.equal(feed.pending('s1'), 'stale');
  send(1, sessions);
  await wait;
  assert.ok(feed.get().sessionsCurrent);
  assert.equal(feed.get().fleetCurrent, false);
  feed.dispose();
});

test('settle gives up', async () => {
  const feed = new FleetFeed({ openEvents: () => new Promise(() => {}) }, () => {});
  feed.resume();
  await feed.settle(10);
  assert.equal(feed.pending('s1'), 'stale');
  feed.dispose();
});

test('a context the server says nothing about is listed as such, before healthy ones', () => {
  const rows = clusterRows(
    decodeFleet({
      selection: { contexts: ['a', 'b', 'c', 'd'] },
      clusters: [
        { context: 'a', health: 'CLUSTER_HEALTH_LIVE' },
        { context: 'b', health: 'CLUSTER_HEALTH_OFFLINE', lastError: 'x' },
        { context: 'd', health: 'CLUSTER_HEALTH_SOMETHING_NEW' },
      ],
    }),
  );
  assert.deepEqual(rows.map((r) => r.context), ['b', 'c', 'd', 'a']);
  assert.equal(fleetTally(rows), '1 live · 1 offline · 2 not reported');
});

test('a cluster that has the name of a context does not lend it its health', () => {
  const { clusters } = decodeFleet({
    clusters: [
      { context: 'ops', clusterName: 'prod', health: 'CLUSTER_HEALTH_LIVE' },
      { context: 'prod', clusterName: 'p1', health: 'CLUSTER_HEALTH_OFFLINE' },
    ],
  });
  assert.equal(statusOf(clusters, 'prod')?.health, 'CLUSTER_HEALTH_OFFLINE');
  assert.equal(statusOf(clusters, 'p1'), undefined);
});

test('an unknown mode or status is never taken for a safe one', () => {
  const s = decodeSession({ sessionId: 's', mode: 'AGENT_MODE_YOLO', status: 7 });
  assert.equal(s.mode, 'AGENT_MODE_UNSPECIFIED');
  assert.equal(s.status, 'SESSION_STATUS_UNSPECIFIED');
  assert.throws(() => decodeSession({ sessionId: 's', pendingApproval: { verb: 'scale' } }), /without an id/);
});
