// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

export type Parsed<T> = { ok: true; value: T } | { ok: false; reason: string };

export interface ServerAddress {
  /** Origin and any path prefix, without a trailing slash. */
  baseUrl: string;
  /** What to show the person: host and any port. */
  host: string;
}

// Loopback, and the Android emulator's name for the machine it runs on.
// Nothing here leaves the machine, so there is nobody to read the token.
const plainHttpHosts = new Set(['localhost', '127.0.0.1', '10.0.2.2']);

export function parseServerAddress(input: string): Parsed<ServerAddress> {
  const raw = input.trim();
  if (raw === '') return no('Enter the address of your scry server.');
  // Look-alike letters in a host name are the one spoof a person cannot see.
  // eslint-disable-next-line no-control-regex
  if (/[^\x21-\x7e]/.test(raw)) return no('The address has a character that does not belong in one.');

  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `https://${raw}`;
  let url: URL;
  try {
    url = new URL(withScheme);
  } catch {
    return no('That is not an address. It should look like https://host.example.ts.net');
  }

  const host = url.hostname.toLowerCase();
  if (host === '') return no('The address has no host name.');
  if (url.protocol !== 'https:' && url.protocol !== 'http:') {
    return no('The address must start with https://');
  }
  if (url.protocol === 'http:' && !plainHttpHosts.has(host)) {
    return no('Use https://. Over plain http anyone on the way could read the key to your clusters.');
  }
  if (url.username !== '' || url.password !== '') {
    return no('Leave the user name and password out of the address.');
  }
  if (url.search !== '' || url.hash !== '') {
    return no('Leave out everything after ? or # in the address.');
  }

  const path = url.pathname.replace(/\/+$/, '');
  const authority = url.port === '' ? host : `${host}:${url.port}`;
  return { ok: true, value: { baseUrl: `${url.protocol}//${authority}${path}`, host: authority } };
}

/** Accepts the code however it was typed; returns it as the server prints it. */
export function parseCode(input: string): Parsed<string> {
  const code = input.replace(/[\s-]/g, '').toUpperCase();
  if (code === '') return no('Enter the pairing code.');
  if (!/^[A-Z0-9]{10}$/.test(code)) return no('The code is 10 letters and digits, like ABCDE-FGHJK.');
  return { ok: true, value: `${code.slice(0, 5)}-${code.slice(5)}` };
}

const no = (reason: string) => ({ ok: false, reason }) as const;
