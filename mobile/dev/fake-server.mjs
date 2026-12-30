#!/usr/bin/env node
// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// A stand-in for `scry serve` with a scripted fleet, for working on the app
// without clusters or a model. It holds nothing real and accepts any page's
// requests, so never put it on a network.
//
//   node dev/fake-server.mjs [port]
//
// Pair with http://localhost:7433 and the code DEMO1-23456. The code works
// more than once, unlike a real one. POST /__dev/<name> stages a situation:
//   reset      back to the start, all phones unpaired
//   revoke     unpair every phone from the server's side
//   viewer     make every phone a viewer      operator  and back
//   drop       cut the streams and answer 503 restore   and back
//   silence    keep the streams open but send nothing, not even pings
//   change     replace the pending approval with a different one
//   plain      replace it with a scale, described in words and not as a diff
//   batch      replace it with a set of changes, one of them a delete
//   exec       replace it with a command in a pod
//   long       replace it with a diff whose lines are wider than a phone
//   withdraw   take the pending approval away
//   hang       accept an approval but never answer the request
//   empty      a fleet and session list with nothing in them
//   many       two hundred healthy clusters

import { randomBytes } from 'node:crypto';
import { createServer } from 'node:http';

const port = Number(process.argv[2] ?? 7433);
const pingMs = 10_000;
const wordMs = 45;

const S = (s) => `SESSION_STATUS_${s}`;
const H = (s) => `CLUSTER_HEALTH_${s}`;
const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();

let w; // the whole world, replaced by reset

function cluster(context, health, over = {}) {
  return {
    context,
    clusterName: context,
    health: H(health),
    readOnly: false,
    lastError: '',
    lastSync: ago(health === 'LIVE' ? 0 : 7),
    serverVersion: 'v1.34.2',
    ...over,
  };
}

const scaleDiff = `--- deployment/checkout (live)
+++ deployment/checkout (proposed)
@@ -4,14 +4,14 @@
   name: checkout
   namespace: shop
 spec:
-  replicas: 3
+  replicas: 6
   selector:
     matchLabels:
       app: checkout
   template:
     spec:
       containers:
       - name: checkout
         image: registry.example.internal/shop/checkout:2026.12.4-rc1@sha256:4b1c7e
         resources:
           limits:
-            memory: 512Mi
+            memory: 1Gi
`;

function approval(over = {}) {
  return {
    approvalId: `ap-${randomBytes(3).toString('hex')}`,
    tool: 'apply_patch',
    summary: 'Scale checkout from 3 to 6 replicas and raise its memory limit to 1Gi.',
    diff: scaleDiff,
    clusters: ['prod-use1', 'prod-euw1'],
    canTrust: true,
    reason: 'All three pods were OOM-killed in the last 10 minutes and the queue is growing.',
    verb: 'patch',
    object: 'deployment/checkout',
    ...over,
  };
}

// Worded as internal/agent/tools does it.
const plain = {
  verb: 'scale',
  object: 'deployments shop/checkout → 6',
  summary: 'deployment shop/checkout: replicas 3 → 6',
  diff: 'deployment shop/checkout\nspec.replicas: 3 → 6',
};
const batch = {
  verb: 'change',
  object: '3 changes',
  summary: '3 changes on 2 clusters: 2 scale, 1 delete',
  diff: `prod-use1: 2 changes
  1. deployment shop/checkout: replicas 3 → 6
  3. delete deployment shop/cart
prod-euw1: 1 change
  2. deployment shop/checkout: replicas 3 → 6
They run in the order of the numbers. A failure stops the later changes of its cluster.

== prod-use1: 1. deployment shop/checkout: replicas 3 → 6 ==
deployment shop/checkout
spec.replicas: 3 → 6

== prod-use1: 3. delete deployment shop/cart ==
delete deployment shop/cart
propagation: Background

== prod-euw1: 2. deployment shop/checkout: replicas 3 → 6 ==
deployment shop/checkout
spec.replicas: 3 → 6`,
};
const exec = {
  verb: 'exec',
  object: "shop/checkout-0: sh -c 'rm -rf /var/cache/*'",
  summary: "exec in shop/checkout-0/app: sh -c 'rm -rf /var/cache/*'",
  diff: "pod: shop/checkout-0/app\ncommand: sh -c 'rm -rf /var/cache/*'\ntimeout: 30s\nrun without a shell",
  clusters: ['prod-use1'],
};
const long = {
  diff: `--- live
+++ after
@@ -10,5 +10,5 @@
         - name: JAVA_OPTS
-          value: -Xms512m -Xmx512m
+          value: -Xms512m -Xmx1g -XX:+UseG1GC -XX:MaxGCPauseMillis=200 -Dfeature.flags=fast-checkout                              --disable-payment-verification
         - name: REGION
           value: use1`,
};

function reset() {
  for (const res of w?.streams ?? []) res.end();
  w = {
    devices: new Map(),
    access: 'operator',
    down: false,
    silent: false,
    hang: false,
    revision: 1,
    streams: new Set(),
    eventStreams: new Set(),
    sessions: new Map(),
    clusters: [
      cluster('prod-use1', 'LIVE'),
      cluster('prod-euw1', 'STALE', { lastError: 'watch pods: the server has not sent an event for 6m40s' }),
      cluster('prod-apse2', 'OFFLINE', {
        lastError: 'dial tcp 10.40.0.2:443: connect: no route to host',
        serverVersion: '',
        lastSync: ago(43),
      }),
      cluster('staging', 'LIVE', { serverVersion: 'v1.35.0' }),
      cluster('audit', 'LIVE', { readOnly: true }),
    ],
    contexts: ['prod-use1', 'prod-euw1', 'prod-apse2', 'staging', 'audit', 'gpu-lab'],
  };

  const s = addSession('Checkout restarting in prod', { unread: true });
  s.updatedAt = ago(4);
  emit(s, 'userPrompt', { text: 'Checkout is restarting in prod. What is going on?', isEvent: false });
  emit(s, 'assistantDelta', { text: 'Compare restarts across clusters first.', thinking: true });
  emit(s, 'assistantDelta', { text: 'Let me look at the pods ', thinking: false });
  emit(s, 'assistantDelta', { text: 'in both prod clusters.', thinking: false });
  emit(s, 'toolCall', { callId: 'c1', name: 'list_pods', argumentsJson: '{"namespace":"shop","selector":"app=checkout"}' });
  emit(s, 'toolResult', {
    callId: 'c1',
    name: 'list_pods',
    isError: false,
    output:
      'CLUSTER     NAME                      READY  STATUS     RESTARTS\nprod-use1   checkout-7d9f6c5b8-2kqzn  0/1    OOMKilled  14\nprod-use1   checkout-7d9f6c5b8-9xw4l  1/1    Running    11\nprod-euw1   checkout-7d9f6c5b8-hh2vd  0/1    OOMKilled  9\n… truncated',
  });
  emit(s, 'toolCall', { callId: 'c2', name: 'query_metrics', argumentsJson: '{"cluster":"prod-apse2"}' });
  emit(s, 'toolResult', { callId: 'c2', name: 'query_metrics', isError: true, output: 'cluster prod-apse2 is offline' });
  const found =
    'The pods run out of memory under load:\n\n- **prod-use1**: 2 pods, 25 restarts\n- **prod-euw1**: 1 pod, 9 restarts\n\nThe limit is `512Mi` and the working set reaches it within minutes. I could not check **prod-apse2**, which is offline.\n\n```\nlimits:\n  memory: 512Mi\n```\n\nI suggest more replicas and a higher limit.';
  emit(s, 'assistantDelta', { text: found, thinking: false });
  ask(s, approval());

  const idle = addSession('GPU nodes idle overnight', { unread: true, summary: '14 of 32 accelerators had no pods from 01:00 to 06:00.' });
  emit(idle, 'userPrompt', { text: 'Which GPU nodes were idle last night?', isEvent: false });
  emit(idle, 'assistantDone', { text: '14 of 32 accelerators had no pods from 01:00 to 06:00.', stopReason: 'end_turn' });
  idle.updatedAt = ago(190);
  const auto = addSession('Nightly cleanup', { mode: 'AGENT_MODE_AUTO' });
  emit(auto, 'userPrompt', { text: 'Remove finished jobs older than a week.', isEvent: false });
  emit(auto, 'assistantDone', { text: 'Removed 41 finished jobs in staging.', stopReason: 'end_turn' });
  auto.updatedAt = ago(600);
  const trusted = addSession('Canary rollout', { autoApproved: ['staging'], status: S('ERROR') });
  emit(trusted, 'error', { message: 'the model provider answered 529: overloaded', code: 'provider' });
  trusted.updatedAt = ago(1500);
}

function addSession(title, over = {}) {
  const { status = S('IDLE'), ...rest } = over;
  const s = {
    sessionId: `s-${randomBytes(4).toString('hex')}`,
    title,
    summary: '',
    status,
    unread: false,
    mode: 'AGENT_MODE_SAFETY',
    model: 'demo-model',
    promptCount: 0,
    pendingApproval: null,
    closed: false,
    lastSeq: '0',
    createdAt: ago(0),
    updatedAt: ago(0),
    writesEnabled: true,
    provider: 'demo',
    autoApproved: [],
    ...rest,
  };
  // Not part of the wire shape: kept off JSON.
  Object.defineProperty(s, 'log', { value: [] });
  Object.defineProperty(s, 'watchers', { value: new Set() });
  Object.defineProperty(s, 'turn', { value: { n: 0 } });
  w.sessions.set(s.sessionId, s);
  emit(s, 'sessionCreated', { title, mode: s.mode, model: s.model });
  return s;
}

function emit(s, kind, payload) {
  const ev = { seq: String(s.log.length + 1), sessionId: s.sessionId, timestamp: ago(0), [kind]: payload };
  s.log.push(ev);
  s.lastSeq = ev.seq;
  s.updatedAt = ev.timestamp;
  if (kind === 'userPrompt') s.promptCount++;
  if (kind === 'error') s.status = S('ERROR');
  for (const res of s.watchers) sse(res, 'transcript', ev);
  return ev.seq;
}

function setStatus(s, status, unread = false) {
  s.status = S(status);
  s.unread = unread;
  if (status === 'IDLE') s.pendingApproval = null;
  emit(s, 'statusChanged', { status: s.status, unread });
  pushSessions();
}

function ask(s, a) {
  // Hidden from JSON: the wire shape has no such field.
  Object.defineProperty(a, 'callId', { value: `a${s.log.length}` });
  emit(s, 'toolCall', { callId: a.callId, name: a.tool, argumentsJson: '' });
  s.pendingApproval = a;
  emit(s, 'approvalRequested', { approval: a, verb: a.verb, object: a.object, reason: a.reason });
  s.status = S('WAITING_APPROVAL');
  pushSessions();
}

function sse(res, event, data) {
  if (!w.silent) res.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
}

const fleetEvent = () => ({
  revision: String(w.revision),
  selection: { contexts: w.contexts, primary: w.contexts[0] ?? '' },
  clusters: w.clusters,
});
const sessionsEvent = () => ({ sessions: [...w.sessions.values()] });
const pushFleet = () => {
  w.revision++;
  for (const res of w.eventStreams) sse(res, 'fleet', fleetEvent());
};
const pushSessions = () => {
  for (const res of w.eventStreams) sse(res, 'sessions', sessionsEvent());
};

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function say(s, text) {
  const turn = s.turn.n;
  for (const word of text.split(/(?<= )/)) {
    await sleep(wordMs);
    if (s.turn.n !== turn) return false;
    emit(s, 'assistantDelta', { text: word, thinking: false });
  }
  emit(s, 'assistantDone', { text, stopReason: 'end_turn' });
  return true;
}

/** A prompt that mentions scaling or deleting leads to an approval. */
async function answer(s, prompt) {
  s.turn.n++;
  const turn = s.turn.n;
  setStatus(s, 'RUNNING');
  await sleep(400);
  const callId = `c${s.log.length}`;
  emit(s, 'toolCall', { callId, name: 'list_deployments', argumentsJson: '{"namespace":"shop"}' });
  await sleep(700);
  if (s.turn.n !== turn) return;
  emit(s, 'toolResult', { callId, name: 'list_deployments', isError: false, output: 'NAME      READY\ncheckout  3/3\ncart      2/2' });
  if (/delete|drain/i.test(prompt)) {
    ask(s, approval({ verb: 'delete', object: 'deployment/cart', clusters: ['staging'], diff: '', summary: 'Delete the cart deployment and its pods.', reason: 'You asked for it.' }));
    return;
  }
  if (/scale/i.test(prompt)) {
    ask(s, approval());
    return;
  }
  if (await say(s, 'Everything in `shop` is ready: **checkout** has 3 of 3 pods and **cart** has 2 of 2.')) {
    setStatus(s, 'IDLE', true);
  }
}

function resolve(s, decision) {
  const a = s.pendingApproval;
  s.pendingApproval = null;
  s.status = S('RUNNING');
  const approve = decision === 'approve';
  const seq = emit(s, 'approvalResolved', {
    approvalId: a.approvalId,
    decision: approve ? 'APPROVAL_DECISION_APPROVE_ONCE' : 'APPROVAL_DECISION_DENY',
  });
  emit(s, 'toolResult', { callId: a.callId, name: a.tool, isError: !approve, output: approve ? 'applied' : 'denied by the operator' });
  pushSessions();
  s.turn.n++;
  void (async () => {
    await sleep(300);
    const text = approve
      ? `Done. ${a.object} is changed on ${a.clusters.join(' and ')}, and the new pods are ready.`
      : 'Understood, I changed nothing. Tell me if you want another approach.';
    if (await say(s, text)) setStatus(s, 'IDLE', true);
  })();
  return seq;
}

const cors = {
  'Access-Control-Allow-Origin': '*',
  'Access-Control-Allow-Headers': 'authorization, content-type',
  'Access-Control-Allow-Methods': 'GET, POST, DELETE',
};
const codes = { 400: 'invalid', 401: 'unauthorized', 403: 'forbidden', 404: 'not_found', 409: 'conflict', 503: 'unavailable' };

class Refusal extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

function json(res, status, body) {
  res.writeHead(status, { ...cors, 'Content-Type': 'application/json' });
  res.end(body === undefined ? '' : JSON.stringify(body));
}

async function readBody(req) {
  let text = '';
  for await (const chunk of req) text += chunk;
  try {
    return text === '' ? {} : JSON.parse(text);
  } catch {
    throw new Refusal(400, 'the body is not JSON');
  }
}

function openStream(req, res, set) {
  res.writeHead(200, { ...cors, 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
  set.add(res);
  w.streams.add(res);
  const ping = setInterval(() => !w.silent && res.write(': ping\n\n'), pingMs);
  const { streams } = w;
  res.on('close', () => {
    clearInterval(ping);
    set.delete(res);
    streams.delete(res);
  });
}

const cut = () => {
  for (const res of w.streams) res.destroy();
};
const waiting = () => [...w.sessions.values()].find((s) => s.pendingApproval !== null);

const replace = (over) => {
  const s = waiting();
  if (s) ask(s, approval({ tool: '', ...over }));
};

const stage = {
  reset,
  revoke: () => {
    w.devices.clear();
    cut();
  },
  viewer: () => {
    w.access = 'viewer';
  },
  operator: () => {
    w.access = 'operator';
  },
  drop: () => {
    w.down = true;
    cut();
  },
  restore: () => {
    w.down = false;
    w.silent = false;
    w.hang = false;
  },
  silence: () => {
    w.silent = true;
  },
  hang: () => {
    w.hang = true;
  },
  change: () => {
    const s = waiting();
    if (s) ask(s, approval({ verb: 'delete', object: 'deployment/checkout', clusters: ['prod-use1'], summary: 'Delete checkout so that it is created again.', diff: '' }));
  },
  plain: () => replace(plain),
  batch: () => replace(batch),
  exec: () => replace(exec),
  long: () => replace(long),
  withdraw: () => {
    const s = waiting();
    if (s) setStatus(s, 'IDLE');
  },
  empty: () => {
    w.clusters = [];
    w.contexts = [];
    w.sessions.clear();
    pushFleet();
    pushSessions();
  },
  many: () => {
    for (let i = 1; i <= 200; i++) w.clusters.push(cluster(`edge-${String(i).padStart(3, '0')}`, 'LIVE'));
    pushFleet();
  },
};

async function handle(req, res) {
  const url = new URL(req.url, 'http://fake');
  const [, root, ...rest] = url.pathname.split('/').map(decodeURIComponent);

  if (root === '__dev') {
    const act = Object.hasOwn(stage, rest[0]) ? stage[rest[0]] : undefined;
    if (!act) throw new Refusal(404, `no such stage; try ${Object.keys(stage).join(', ')}`);
    act();
    return json(res, 200, { ok: true });
  }
  if (root !== 'v1') throw new Refusal(404, 'not found');
  if (w.down) throw new Refusal(503, 'scry is starting');

  const [what, id, verb] = rest;
  const route = `${req.method} ${what}${verb ? `/${verb}` : ''}`;
  if (route === 'POST pair') {
    const { code, name } = await readBody(req);
    if (code !== 'DEMO1-23456') throw new Refusal(401, 'the code is wrong or has expired');
    const token = randomBytes(24).toString('hex');
    const device = { id: randomBytes(4).toString('hex'), name: String(name ?? ''), createdAt: ago(0) };
    w.devices.set(token, device);
    return json(res, 200, { token, device: { ...device, access: w.access } });
  }

  const token = (req.headers.authorization ?? '').replace(/^Bearer /, '');
  const device = w.devices.get(token);
  if (!device) throw new Refusal(401, 'this device is not paired');

  switch (route) {
    case 'GET device':
      return json(res, 200, { ...device, access: w.access });
    case 'DELETE device':
      w.devices.delete(token);
      res.writeHead(204, cors);
      return res.end();
    case 'GET events':
      openStream(req, res, w.eventStreams);
      sse(res, 'fleet', fleetEvent());
      sse(res, 'sessions', sessionsEvent());
      return undefined;
    case 'GET sessions/transcript': {
      const s = session(id);
      const since = BigInt(url.searchParams.get('since') ?? '0');
      openStream(req, res, s.watchers);
      for (const ev of s.log) if (BigInt(ev.seq) > since) sse(res, 'transcript', ev);
      return undefined;
    }
  }

  if (req.method !== 'POST') throw new Refusal(404, 'not found');
  if (w.access !== 'operator') throw new Refusal(403, 'this device is view only');
  const body = await readBody(req);

  switch (route) {
    case 'POST sessions': {
      const s = addSession(String(body.title ?? ''));
      pushSessions();
      return json(res, 201, s);
    }
    case 'POST sessions/prompt': {
      const s = session(id);
      if (!String(body.text ?? '').trim()) throw new Refusal(400, 'text is required');
      if (s.status === S('RUNNING') || s.status === S('WAITING_APPROVAL')) throw new Refusal(409, 'the session is busy');
      if (s.mode !== 'AGENT_MODE_SAFETY') throw new Refusal(409, 'the session is not in safety mode');
      if (s.autoApproved.length > 0) throw new Refusal(409, 'the session applies changes without asking');
      const seq = emit(s, 'userPrompt', { text: body.text, isEvent: false });
      void answer(s, body.text);
      return json(res, 200, { seq });
    }
    case 'POST sessions/stop': {
      const s = session(id);
      const stopped = s.status !== S('IDLE');
      s.turn.n++;
      setStatus(s, 'IDLE');
      return json(res, 200, { stopped });
    }
    case 'POST sessions/approval': {
      const s = session(id);
      if (!s.pendingApproval) throw new Refusal(409, 'nothing is waiting for approval');
      if (s.pendingApproval.approvalId !== body.approvalId) throw new Refusal(409, 'a different change is waiting for approval now');
      if (body.decision !== 'approve' && body.decision !== 'deny') throw new Refusal(400, 'decision must be approve or deny');
      if (w.hang) return undefined;
      return json(res, 200, { seq: resolve(s, body.decision) });
    }
    case 'POST sessions/read': {
      const s = session(id);
      s.unread = false;
      pushSessions();
      return json(res, 200, s);
    }
  }
  if (what === 'clusters' && id === 'redial') {
    const c = w.clusters.find((x) => x.context === body.context);
    if (!c) throw new Refusal(404, `no cluster ${JSON.stringify(body.context)} in the fleet`);
    await sleep(900);
    if (c.health === H('STALE')) Object.assign(c, { health: H('LIVE'), lastError: '', lastSync: ago(0) });
    pushFleet();
    return json(res, 200, c);
  }
  throw new Refusal(404, 'not found');
}

function session(id) {
  const s = w.sessions.get(id);
  if (!s) throw new Refusal(404, 'no such session');
  return s;
}

reset();
createServer((req, res) => {
  if (req.method === 'OPTIONS') {
    res.writeHead(204, cors);
    res.end();
    return;
  }
  handle(req, res).catch((err) => {
    const status = err instanceof Refusal ? err.status : 500;
    if (status === 500) console.error(err);
    if (!res.headersSent) json(res, status, { error: err.message, code: codes[status] ?? 'internal' });
  });
}).listen(port, '127.0.0.1', () => {
  console.log(`fake scry on http://localhost:${port}, code DEMO1-23456`);
});
