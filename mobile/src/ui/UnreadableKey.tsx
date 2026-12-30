// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useState } from 'react';
import { ScrollView } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useApp } from '../state/app.tsx';
import { visible } from '../text/visible.ts';
import { Button, Note, Txt } from './kit.tsx';
import { Screen } from './Screen.tsx';
import { gutter } from './theme.ts';

/** Shown when the keychain fails, which must not be mistaken for being unpaired. */
export function UnreadableKey({ reason }: { reason: string }) {
  const insets = useSafeAreaInsets();
  const { readKey, pairAnew } = useApp();
  const [busy, setBusy] = useState(false);

  const retry = async () => {
    setBusy(true);
    await readKey();
    setBusy(false);
  };

  return (
    <Screen title="Could not read the key">
      <ScrollView contentContainerStyle={{ padding: gutter, paddingBottom: gutter + insets.bottom, gap: 16 }}>
        <Note tone="yellow">{`The phone's key store did not answer: ${visible(reason)}`}</Note>
        <Txt>
          This phone may still be paired. Nothing was erased. It tries again each time you come back to the app.
        </Txt>
        <Button kind="primary" label="Retry" busy={busy} onPress={() => void retry()} />
        <Txt size={14} tone="muted">
          If this keeps happening, pair again with a new code from the server.
        </Txt>
        <Button kind="quiet" label="Pair again instead" disabled={busy} onPress={pairAnew} />
      </ScrollView>
    </Screen>
  );
}
