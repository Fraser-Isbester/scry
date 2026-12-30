// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import * as LocalAuthentication from 'expo-local-authentication';
import { Platform } from 'react-native';

import type { Identity } from '../approval/decide.ts';
import type { UnlockPrompt } from '../approval/wording.ts';

/** Asks the phone's own lock (face, finger or passcode) who is holding it. */
export async function identify(prompt: UnlockPrompt): Promise<Identity> {
  const level = await LocalAuthentication.getEnrolledLevelAsync();
  if (level === LocalAuthentication.SecurityLevel.NONE) return 'unavailable';

  const result = await LocalAuthentication.authenticateAsync({
    promptMessage: Platform.OS === 'android' ? prompt.title : prompt.sentence,
    promptSubtitle: prompt.subtitle,
    promptDescription: prompt.description,
    cancelLabel: 'Cancel',
  });
  if (result.success) return 'confirmed';
  // Only "there is no lock" may fall back to a plain confirmation. A failed,
  // cancelled or locked-out check is a no.
  return result.error === 'not_enrolled' || result.error === 'passcode_not_set' ? 'unavailable' : 'cancelled';
}

export async function hasLock(): Promise<boolean> {
  return (await LocalAuthentication.getEnrolledLevelAsync()) !== LocalAuthentication.SecurityLevel.NONE;
}
