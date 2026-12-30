// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import assert from 'node:assert/strict';
import { after, before, describe, test } from 'node:test';

// What Expo installs as URL on a phone. It is not Node's, so both are checked.
// @ts-ignore -- ships without types that resolve here
import { URL as PhoneURL } from 'whatwg-url-minimum';

import { parseCode, parseServerAddress } from '../src/pairing/address.ts';

const NodeURL = globalThis.URL;

for (const [name, impl] of [
  ['node URL', NodeURL],
  ['phone URL', PhoneURL as typeof URL],
] as const) {
  describe(name, () => {
    before(() => {
      globalThis.URL = impl;
    });
    after(() => {
      globalThis.URL = NodeURL;
    });

    const ok: [string, string, string][] = [
      ['https://ops.tail1.ts.net', 'https://ops.tail1.ts.net', 'ops.tail1.ts.net'],
      ['  ops.tail1.ts.net/ ', 'https://ops.tail1.ts.net', 'ops.tail1.ts.net'],
      ['HTTPS://Ops.Example:8443/scry//', 'https://ops.example:8443/scry', 'ops.example:8443'],
      ['https://ops.example:443', 'https://ops.example', 'ops.example'],
      ['http://localhost:7433', 'http://localhost:7433', 'localhost:7433'],
      ['http://127.0.0.1:7433/', 'http://127.0.0.1:7433', '127.0.0.1:7433'],
    ];
    for (const [input, baseUrl, host] of ok) {
      test(`accepts ${input.trim()}`, () => {
        assert.deepEqual(parseServerAddress(input), { ok: true, value: { baseUrl, host } });
      });
    }

    const bad = [
      '',
      'http://ops.example',
      'http://192.168.1.4:7433',
      'http://10.0.2.2:7433', // The host of an emulator, but on a phone anyone's.
      'http://localhost.evil.example',
      'http://localhost@evil.example',
      'http://127.0.0.1.evil.example',
      'https://user:pw@ops.example',
      'https://ops.example?x=1',
      'https://ops.example/#x',
      'ftp://ops.example',
      'javascript://ops.example',
      'https://',
      'https://ops .example',
      'https://оps.example', // Cyrillic o
      'https://ops.example\u202e',
    ];
    for (const input of bad) {
      test(`refuses ${JSON.stringify(input)}`, () => {
        assert.equal(parseServerAddress(input).ok, false);
      });
    }
  });
}

test('codes are read however they are typed', () => {
  for (const input of ['ABCDE-FGHJK', 'abcdefghjk', ' abcde fghjk ', 'AB-CDE-FGHJK']) {
    assert.deepEqual(parseCode(input), { ok: true, value: 'ABCDE-FGHJK' });
  }
  for (const input of ['', 'ABCDE', 'ABCDE-FGHJKL', 'ABCDE_FGHJ']) assert.equal(parseCode(input).ok, false);
});
