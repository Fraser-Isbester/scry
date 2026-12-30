// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { decodeCluster, decodeDevice, decodeSession } from './decode.ts';
import { apiErrorFrom, messageOf, NoAnswerError } from './errors.ts';
import type { ClusterStatus, Device, SessionSnapshot } from './types.ts';

export type Decision = 'approve' | 'deny';

export interface ScryClient {
  device(): Promise<Device>;
  /** Unpairs this phone on the server. */
  deleteDevice(): Promise<void>;
  createSession(title: string): Promise<SessionSnapshot>;
  prompt(sessionId: string, text: string): Promise<void>;
  /** Resolves to false when there was no turn to stop. */
  stop(sessionId: string): Promise<boolean>;
  resolveApproval(sessionId: string, approvalId: string, decision: Decision): Promise<void>;
  markRead(sessionId: string): Promise<void>;
  redial(context: string): Promise<ClusterStatus>;
  openEvents(signal: AbortSignal): Promise<ReadableStream<Uint8Array>>;
  openTranscript(sessionId: string, since: string, signal: AbortSignal): Promise<ReadableStream<Uint8Array>>;
}

/** The part of fetch this client uses, so that tests and platforms can supply it. */
export type FetchLike = (
  url: string,
  init: {
    method: string;
    headers: Record<string, string>;
    body?: string;
    signal: AbortSignal;
    redirect: 'error';
    credentials: 'omit';
  },
) => Promise<{
  ok: boolean;
  status: number;
  text(): Promise<string>;
  body: ReadableStream<Uint8Array> | null;
}>;

const requestTimeoutMs = 15_000;

interface Target {
  baseUrl: string;
  token?: string;
  fetch: FetchLike;
}

async function send(
  t: Target,
  method: string,
  path: string,
  opts: { body?: unknown; accept?: string; signal: AbortSignal },
) {
  const headers: Record<string, string> = { Accept: opts.accept ?? 'application/json' };
  if (t.token !== undefined) headers.Authorization = `Bearer ${t.token}`;
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  return t.fetch(t.baseUrl + path, {
    method,
    headers,
    ...(opts.body === undefined ? {} : { body: JSON.stringify(opts.body) }),
    signal: opts.signal,
    // The token is for one host. Following a redirect could hand it to another.
    redirect: 'error',
    credentials: 'omit',
  });
}

async function call(t: Target, method: string, path: string, body?: unknown): Promise<unknown> {
  const abort = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    abort.abort();
  }, requestTimeoutMs);

  let status: number;
  let ok: boolean;
  let text: string;
  try {
    const res = await send(t, method, path, { body, signal: abort.signal });
    ({ status, ok } = res);
    text = await res.text();
  } catch (err) {
    throw new NoAnswerError(
      timedOut ? `no answer within ${requestTimeoutMs / 1000} s` : `cannot reach the server: ${messageOf(err)}`,
    );
  } finally {
    clearTimeout(timer);
  }

  if (!ok) throw apiErrorFrom(status, text);
  if (text === '') return undefined;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    throw new NoAnswerError('the server sent an answer this app cannot read');
  }
}

export interface Pairing {
  token: string;
  device: Device;
}

/** Trades a one-time code for this phone's token. The only call without one. */
export async function pair(
  fetch: FetchLike,
  baseUrl: string,
  code: string,
  name: string,
): Promise<Pairing> {
  const res = await call({ baseUrl, fetch }, 'POST', '/v1/pair', { code, name });
  const token = typeof res === 'object' && res !== null && 'token' in res ? res.token : undefined;
  if (typeof token !== 'string' || token === '') {
    throw new NoAnswerError('the server accepted the code but sent no token');
  }
  return { token, device: decodeDevice((res as { device?: unknown }).device) };
}

export function httpClient(baseUrl: string, token: string, fetch: FetchLike): ScryClient {
  const target: Target = { baseUrl, token, fetch };
  const session = (id: string, rest = '') => `/v1/sessions/${encodeURIComponent(id)}${rest}`;

  async function open(path: string, signal: AbortSignal): Promise<ReadableStream<Uint8Array>> {
    const res = await send(target, 'GET', path, { accept: 'text/event-stream', signal });
    if (!res.ok) throw apiErrorFrom(res.status, await res.text());
    if (res.body === null) throw new NoAnswerError('the server sent an empty stream');
    return res.body;
  }

  return {
    device: async () => decodeDevice(await call(target, 'GET', '/v1/device')),
    deleteDevice: async () => {
      await call(target, 'DELETE', '/v1/device');
    },
    createSession: async (title) => decodeSession(await call(target, 'POST', '/v1/sessions', { title })),
    prompt: async (id, text) => {
      await call(target, 'POST', session(id, '/prompt'), { text });
    },
    stop: async (id) => {
      const res = await call(target, 'POST', session(id, '/stop'));
      return typeof res === 'object' && res !== null && 'stopped' in res && res.stopped === true;
    },
    resolveApproval: async (id, approvalId, decision) => {
      await call(target, 'POST', session(id, '/approval'), { approvalId, decision });
    },
    markRead: async (id) => {
      await call(target, 'POST', session(id, '/read'));
    },
    redial: async (context) => decodeCluster(await call(target, 'POST', '/v1/clusters/redial', { context })),
    openEvents: (signal) => open('/v1/events', signal),
    openTranscript: (id, since, signal) =>
      open(session(id, `/transcript?since=${encodeURIComponent(since)}`), signal),
  };
}
