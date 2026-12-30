// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import * as SecureStore from 'expo-secure-store';

import { decodeCredentials, type Credentials } from './credentials-shape.ts';

const key = 'scry.pairing';
// This-device-only keeps the token out of backups and off a replacement phone:
// a pairing belongs to one device, and is revoked by that device's name.
const options: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.WHEN_UNLOCKED_THIS_DEVICE_ONLY,
};

export async function loadCredentials(): Promise<Credentials | null> {
  return decodeCredentials(await SecureStore.getItemAsync(key, options));
}

export async function saveCredentials(credentials: Credentials): Promise<void> {
  await SecureStore.setItemAsync(key, JSON.stringify(credentials), options);
}

export async function clearCredentials(): Promise<void> {
  await SecureStore.deleteItemAsync(key, options);
}
