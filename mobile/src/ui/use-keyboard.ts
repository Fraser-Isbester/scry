// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useEffect, useState } from 'react';
import { Keyboard, Platform } from 'react-native';

/** Whether the keyboard covers the bottom edge, and with it the home indicator. */
export function useKeyboardUp(): boolean {
  const [up, setUp] = useState(false);
  useEffect(() => {
    // Android has no "will" events.
    const [show, hide] =
      Platform.OS === 'ios' ? (['keyboardWillShow', 'keyboardWillHide'] as const) : (['keyboardDidShow', 'keyboardDidHide'] as const);
    const subs = [Keyboard.addListener(show, () => setUp(true)), Keyboard.addListener(hide, () => setUp(false))];
    return () => subs.forEach((s) => s.remove());
  }, []);
  return up;
}
