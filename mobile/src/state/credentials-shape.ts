// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { decodeDevice } from '../api/decode.ts';
import type { Device } from '../api/types.ts';

export interface Credentials {
  baseUrl: string;
  host: string;
  token: string;
  device: Device;
}

/** Anything unreadable counts as not paired; pairing again repairs it. */
export function decodeCredentials(stored: string | null): Credentials | null {
  if (stored === null) return null;
  try {
    const o = JSON.parse(stored) as Record<string, unknown>;
    const { baseUrl, host, token } = o;
    if (typeof baseUrl !== 'string' || typeof host !== 'string' || typeof token !== 'string') return null;
    return { baseUrl, host, token, device: decodeDevice(o.device) };
  } catch {
    return null;
  }
}
