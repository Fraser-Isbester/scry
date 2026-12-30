// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { Stack, useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { BackHandler, ScrollView, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { ApiError, messageOf } from '../api/errors.ts';
import { parseCode, parseServerAddress } from '../pairing/address.ts';
import { defaultDeviceName, useApp } from '../state/app.tsx';
import { visible } from '../text/visible.ts';
import { useAnnounce } from '../ui/announce.tsx';
import { Button, Field, Note, Txt } from '../ui/kit.tsx';
import { Screen } from '../ui/Screen.tsx';
import { gutter, mono, useTheme } from '../ui/theme.ts';

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? (v[0] ?? '') : (v ?? ''));

/** Also where scry://pair?url=…&code=… lands. A link only fills the form in. */
export default function PairScreen() {
  const params = useLocalSearchParams<{ url?: string; code?: string }>();
  // A second link while this screen is open must replace what the first one
  // filled in, not leave one's host next to the other's code.
  return <PairForm key={`${one(params.url)}|${one(params.code)}`} url={one(params.url)} code={one(params.code)} />;
}

function PairForm({ url, code: linkCode }: { url: string; code: string }) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { state, pair } = useApp();
  const [address, setAddress] = useState(url);
  const [code, setCode] = useState(linkCode);
  const [name, setName] = useState(defaultDeviceName);
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const [warning, setWarning] = useState<string | null>(null);

  useAnnounce(failure ?? warning);

  // A link can land here on top of screens of the server that was just left.
  // Not dismissTo('/'): when a link opened the app on a session, home is not
  // in the stack, and dismissTo would keep that session below it.
  const goHome = () => {
    if (router.canDismiss()) router.dismissAll();
    router.replace('/');
  };

  const server = parseServerAddress(address);
  const parsedCode = parseCode(code);
  const fromLink = url !== '' || linkCode !== '';
  const paired = state.phase === 'paired' ? state.paired : null;
  const notice = state.phase === 'unpaired' ? state.notice : null;

  const submit = async () => {
    setTried(true);
    if (!server.ok || !parsedCode.ok || name.trim() === '') return;
    setBusy(true);
    setFailure(null);
    try {
      const left = await pair(server.value, parsedCode.value, name.trim());
      if (left === null) goHome();
      else setWarning(left);
    } catch (err) {
      setFailure(
        err instanceof ApiError && err.status === 401
          ? `The code was not accepted: ${err.message}. Codes work once and expire; ask for a new one.`
          : messageOf(err),
      );
    } finally {
      setBusy(false);
    }
  };

  if (warning !== null) {
    return <Warned text={warning} onContinue={goHome} />;
  }

  return (
    <Screen title="Pair with a server" back={paired !== null}>
      <ScrollView
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ padding: gutter, paddingBottom: gutter + insets.bottom, gap: 20, maxWidth: 560, width: '100%', alignSelf: 'center' }}
      >
        {notice ? <Note tone="yellow">{visible(notice)}</Note> : null}
        {paired ? (
          <Note tone="yellow">
            {`This phone is paired with ${paired.credentials.host}. Pairing here replaces that.`}
          </Note>
        ) : null}

        <Txt tone="muted">
          On the machine that runs scry, start a pairing. It prints an address and a code that works once.
        </Txt>

        <Field
          label="Server address"
          value={address}
          onChangeText={setAddress}
          placeholder="https://host.example.ts.net"
          autoCapitalize="none"
          autoCorrect={false}
          autoComplete="off"
          keyboardType="url"
          error={(tried || (fromLink && address !== '')) && !server.ok ? server.reason : null}
        />
        <Field
          label="Pairing code"
          value={code}
          onChangeText={setCode}
          placeholder="ABCDE-FGHJK"
          autoCapitalize="characters"
          autoCorrect={false}
          autoComplete="off"
          style={{ fontFamily: mono, letterSpacing: 1 }}
          error={tried && !parsedCode.ok ? parsedCode.reason : null}
        />
        <Field
          label="Name of this phone"
          value={name}
          onChangeText={setName}
          help="How the server lists it, so you can tell which one to remove."
          error={tried && name.trim() === '' ? 'Give this phone a name.' : null}
        />

        {server.ok ? (
          <View style={{ borderWidth: 1, borderColor: theme.line, padding: 12, gap: 4 }}>
            <Txt size={13} tone="muted">
              {fromLink ? 'This link asks to pair with' : 'You are about to pair with'}
            </Txt>
            <Txt mono bold size={17} tone="bright" selectable>
              {server.value.host}
            </Txt>
            <Txt size={13} tone="muted">
              {fromLink
                ? 'Go on only if this is your own server and you asked for the link just now.'
                : 'Everything you type to the agent goes to this server.'}
            </Txt>
          </View>
        ) : null}

        {failure ? <Note tone="orange">{visible(failure)}</Note> : null}
        <Button
          kind="primary"
          busy={busy}
          label={busy ? 'Pairing…' : 'Pair'}
          onPress={() => void submit()}
        />
      </ScrollView>
    </Screen>
  );
}

/** Paired, with something to tell. Every way out leads home, not back to the old server's screens. */
function Warned({ text, onContinue }: { text: string; onContinue: () => void }) {
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      onContinue();
      return true;
    });
    return () => sub.remove();
  });
  return (
    <Screen title="Paired">
      <Stack.Screen options={{ gestureEnabled: false }} />
      <View style={{ padding: gutter, gap: 16 }}>
        <Note tone="yellow">{visible(text)}</Note>
        <Button kind="primary" label="Continue" onPress={onContinue} />
      </View>
    </Screen>
  );
}
