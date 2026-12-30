// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useState } from 'react';
import { TextInput, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { ApiError, messageOf } from '../api/errors.ts';
import { visible } from '../text/visible.ts';
import { Button, inputStyle, Note, Txt } from './kit.tsx';
import { gutter, useTheme } from './theme.ts';

export function sendFailure(err: unknown): string {
  return err instanceof ApiError
    ? `Not sent: ${visible(err.message)}`
    : `No clear answer came back (${visible(messageOf(err))}). It may have been sent; check the conversation before sending it again.`;
}

export function Composer({
  blocked,
  initial,
  initialError,
  onSend,
}: {
  /** Why a prompt cannot be sent now, or null. */
  blocked: string | null;
  initial: string;
  initialError: string | null;
  onSend: (text: string) => Promise<void>;
}) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const [text, setText] = useState(initial);
  const [error, setError] = useState(initialError);
  const [busy, setBusy] = useState(false);

  const send = async () => {
    setBusy(true);
    setError(null);
    try {
      await onSend(text.trim());
      setText('');
    } catch (err) {
      setError(sendFailure(err));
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
        paddingBottom: 10 + insets.bottom,
        gap: 8,
      }}
    >
      {error ? <Note tone="orange">{error}</Note> : null}
      {blocked ? (
        <Txt size={14} tone="muted" accessibilityLiveRegion="polite">
          {blocked}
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
            onChangeText={setText}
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
