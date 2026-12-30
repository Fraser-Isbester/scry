// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import Constants from 'expo-constants';
import { useState } from 'react';
import { ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useApp, usePaired } from '../state/app.tsx';
import { Button, Note, PaneTitle, Txt } from '../ui/kit.tsx';
import { Screen } from '../ui/Screen.tsx';
import { gutter } from '../ui/theme.ts';

export default function SettingsScreen() {
  const insets = useSafeAreaInsets();
  const { unpair } = useApp();
  const { credentials } = usePaired();
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const { device, baseUrl } = credentials;

  return (
    <Screen title="Settings" back>
      <ScrollView contentContainerStyle={{ paddingBottom: gutter + insets.bottom }}>
        <PaneTitle title="server" />
        <Row label="Address" value={baseUrl} mono />

        <PaneTitle title="this phone" />
        <Row label="Name" value={device.name || 'not named'} />
        <Row
          label="Access"
          value={
            device.access === 'operator'
              ? 'Operator: can approve, prompt, stop and redial'
              : 'Viewer: can look, but not approve or prompt'
          }
        />
        {device.createdAt ? <Row label="Paired" value={new Date(device.createdAt).toLocaleString()} /> : null}
        <Row label="App version" value={Constants.expoConfig?.version ?? 'unknown'} mono />

        <PaneTitle title="unpair" />
        <View style={{ paddingHorizontal: gutter, paddingTop: 6, gap: 12 }}>
          {asking ? (
            <>
              <Note tone="yellow">
                {`Unpair from ${credentials.host}? This phone forgets its key. To come back you need a new code from the server.`}
              </Note>
              <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }}>
                <Button grow label="Keep it" disabled={busy} onPress={() => setAsking(false)} />
                <Button
                  grow
                  kind="danger"
                  label={busy ? 'Unpairing…' : 'Unpair'}
                  busy={busy}
                  onPress={() => {
                    setBusy(true);
                    void unpair();
                  }}
                />
              </View>
            </>
          ) : (
            <Button kind="danger" label="Unpair this phone" onPress={() => setAsking(true)} />
          )}
        </View>
      </ScrollView>
    </Screen>
  );
}

function Row({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <View accessible style={{ paddingHorizontal: gutter, paddingVertical: 8, gap: 2 }}>
      <Txt size={13} tone="muted">
        {label}
      </Txt>
      <Txt mono={mono} selectable>
        {value}
      </Txt>
    </View>
  );
}
