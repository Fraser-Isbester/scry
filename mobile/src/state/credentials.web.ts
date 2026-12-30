// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { decodeCredentials, type Credentials } from './credentials-shape.ts';

// The web build exists to test the screens. A browser has no keychain, so the
// token lives only as long as the tab.
const key = 'scry.pairing';

export async function loadCredentials(): Promise<Credentials | null> {
  return decodeCredentials(sessionStorage.getItem(key));
}

export async function saveCredentials(credentials: Credentials): Promise<void> {
  sessionStorage.setItem(key, JSON.stringify(credentials));
}

export async function clearCredentials(): Promise<void> {
  sessionStorage.removeItem(key);
}
