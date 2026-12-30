// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { test } from 'node:test';

import { type FetchLike, httpClient, pair } from '../src/api/client.ts';
import { ApiError, NoAnswerError } from '../src/api/errors.ts';

function fake(status: number, body: string) {
  const calls: { url: string; init: Parameters<FetchLike>[1] }[] = [];
  const fetch: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return { ok: status < 400, status, text: async () => body, body: null };
  };
  return { fetch, calls };
}

test('sends the token, refuses redirects, and escapes ids', async () => {
  const { fetch, calls } = fake(200, '{"seq":"13"}');
  await httpClient('https://h/p', 'secret', fetch).resolveApproval('a/b', 'x', 'approve');
  assert.equal(calls[0]!.url, 'https://h/p/v1/sessions/a%2Fb/approval');
  assert.equal(calls[0]!.init.headers.Authorization, 'Bearer secret');
  assert.equal(calls[0]!.init.redirect, 'error');
  assert.deepEqual(JSON.parse(calls[0]!.init.body!), { approvalId: 'x', decision: 'approve' });
});

test('keeps the reason the server gave', async () => {
  const { fetch } = fake(409, '{"error":"session is busy","code":"conflict"}');
  await assert.rejects(httpClient('https://h', 't', fetch).prompt('s', 'x'), (e: unknown) => {
    assert.ok(e instanceof ApiError);
    assert.deepEqual([e.status, e.code, e.message], [409, 'conflict', 'session is busy']);
    return true;
  });
});

test('a proxy error page is reported by its status, not quoted', async () => {
  const { fetch } = fake(502, '<html>Bad gateway</html>');
  await assert.rejects(httpClient('https://h', 't', fetch).device(), /HTTP 502/);
});

test('no answer is its own kind of error', async () => {
  const down: FetchLike = async () => {
    throw new TypeError('Network request failed');
  };
  await assert.rejects(httpClient('https://h', 't', down).prompt('s', 'x'), NoAnswerError);
});

test('pairing sends no token and insists on getting one', async () => {
  const good = fake(200, '{"token":"t","device":{"id":"d","name":"P","access":"operator"}}');
  assert.equal((await pair(good.fetch, 'https://h', 'ABCDE-FGHJK', 'P')).token, 't');
  assert.equal(good.calls[0]!.init.headers.Authorization, undefined);
  await assert.rejects(pair(fake(200, '{}').fetch, 'https://h', 'A', 'P'), /no token/);
});

test('an empty 204 is fine', async () => {
  await httpClient('https://h', 't', fake(204, '').fetch).deleteDevice();
});
