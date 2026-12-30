// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { type Dispatch, type SetStateAction, useState } from 'react';
import { TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { ApiError, messageOf } from '../api/errors.ts';
import type { Draft } from '../state/drafts.ts';
import { visible } from '../text/visible.ts';
import { useAnnounce } from './announce.tsx';
import { Button, inputStyle, Note, Txt } from './kit.tsx';
import { gutter, useTheme } from './theme.ts';
import { useKeyboardUp } from './use-keyboard.ts';

export function sendFailure(err: unknown): string {
  return err instanceof ApiError
    ? `Not sent: ${visible(err.message)}`
    : `No clear answer came back (${visible(messageOf(err))}). It may have been sent; check the conversation before sending it again.`;
}

export function Composer({
  blocked,
  draft,
  setDraft,
  onSend,
}: {
  /** Why a prompt cannot be sent now, or null. */
  blocked: string | null;
  /** Held by the screen: an approval takes the composer away in mid-sentence. */
  draft: Draft;
  setDraft: Dispatch<SetStateAction<Draft>>;
  onSend: (text: string) => Promise<void>;
}) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const keyboardUp = useKeyboardUp();
  const { text, error } = draft;
  const [busy, setBusy] = useState(false);

  useAnnounce(error);

  const send = async () => {
    setBusy(true);
    setDraft({ text, error: null });
    try {
      await onSend(text.trim());
      // The composer may have come back meanwhile, with something new typed.
      setDraft((now) => (now.text === text ? { text: '', error: null } : now));
    } catch (err) {
      setDraft((now) => ({ ...now, error: sendFailure(err) }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <View
      style={{
        borderTopWidth: 1,
        borderTopColor: theme.line,
        paddingHorizontal: gutter,
        paddingTop: 10,
        paddingBottom: 10 + (keyboardUp ? 0 : insets.bottom),
        gap: 8,
      }}
    >
      {error ? <Note tone="orange">{error}</Note> : null}
      {blocked ? (
        <Txt size={14} tone="muted" accessibilityLiveRegion="polite">
          {visible(blocked)}
        </Txt>
      ) : null}
      {/* Text already typed stays visible while blocked: it is the person's. */}
      {blocked && text === '' ? null : (
        <View style={{ flexDirection: 'row', alignItems: 'flex-end', gap: 8 }}>
          <TextInput
            accessibilityLabel="Prompt"
            placeholder="Ask the agent"
            placeholderTextColor={theme.muted}
            selectionColor={theme.steel}
            multiline
            editable={blocked === null && !busy}
            value={text}
            onChangeText={(next) => setDraft((now) => ({ ...now, text: next }))}
            style={[inputStyle(theme), { flex: 1, maxHeight: 140 }]}
          />
          <Button
            kind="primary"
            label="Send"
            busy={busy}
            disabled={blocked !== null || text.trim() === ''}
            onPress={() => void send()}
          />
        </View>
      )}
    </View>
  );
}
