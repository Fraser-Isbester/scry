// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useRouter } from 'expo-router';
import { useState } from 'react';
import { ScrollView } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { ApiError, messageOf } from '../api/errors.ts';
import { useFeed, usePaired } from '../state/app.tsx';
import { leaveDraft } from '../state/drafts.ts';
import { visible } from '../text/visible.ts';
import { useAnnounce } from '../ui/announce.tsx';
import { sendFailure } from '../ui/Composer.tsx';
import { Button, Field, Note, Txt } from '../ui/kit.tsx';
import { Screen } from '../ui/Screen.tsx';
import { gutter } from '../ui/theme.ts';

export default function NewSessionScreen() {
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { client, access } = usePaired();
  const { sessionsCurrent } = useFeed();
  const [prompt, setPrompt] = useState('');
  const [title, setTitle] = useState('');
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  useAnnounce(failure);

  const blocked = !sessionsCurrent
    ? 'Not connected. A session can be started once the server is back.'
    : access === 'viewer'
      ? 'This phone is view only, so it cannot start a session.'
      : null;

  const start = async () => {
    const text = prompt.trim();
    setBusy(true);
    setFailure(null);
    try {
      const session = await client.createSession(title.trim() || titleFrom(text));
      try {
        await client.prompt(session.sessionId, text);
      } catch (err) {
        leaveDraft(session.sessionId, { text, error: sendFailure(err) });
      }
      router.replace({ pathname: '/session/[id]', params: { id: session.sessionId } });
    } catch (err) {
      setFailure(
        err instanceof ApiError
          ? `The server did not start a session: ${visible(err.message)}`
          : `No clear answer came back (${visible(messageOf(err))}). Check the session list before trying again.`,
      );
      setBusy(false);
    }
  };

  return (
    <Screen title="New session" back>
      <ScrollView
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ padding: gutter, paddingBottom: gutter + insets.bottom, gap: 20 }}
      >
        <Field
          label="What should the agent look at?"
          value={prompt}
          onChangeText={setPrompt}
          multiline
          autoFocus
          placeholder="Why is checkout restarting in prod-euw1?"
          style={{ minHeight: 120, textAlignVertical: 'top' }}
        />
        <Field label="Title (optional)" value={title} onChangeText={setTitle} placeholder={titleFrom(prompt) || 'Taken from the prompt'} />
        <Txt size={14} tone="muted">
          Sessions started here run in safety mode: every change waits for an approval.
        </Txt>
        {failure ? <Note tone="orange">{failure}</Note> : null}
        {blocked ? <Note tone="yellow">{blocked}</Note> : null}
        <Button
          kind="primary"
          label={busy ? 'Starting…' : 'Start session'}
          busy={busy}
          disabled={blocked !== null || prompt.trim() === ''}
          onPress={() => void start()}
        />
      </ScrollView>
    </Screen>
  );
}

function titleFrom(prompt: string): string {
  const line = prompt.trim().split('\n')[0] ?? '';
  return line.length <= 48 ? line : `${line.slice(0, 47).trimEnd()}…`;
}
