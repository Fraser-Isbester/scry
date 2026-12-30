// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { View } from 'react-native';

import type { StreamStatus } from '../api/stream.ts';
import { age } from '../text/age.ts';
import { visible } from '../text/visible.ts';
import { Button, Note, Txt } from './kit.tsx';
import { gutter, useTheme } from './theme.ts';
import { useNow } from './use-now.ts';

/**
 * Says whether what is on screen is current. Always present on the home
 * screen, so that silence is never mistaken for health.
 */
export function ConnectionStrip({
  host,
  stream,
  current,
  haveData,
  onRetry,
}: {
  host: string;
  stream: StreamStatus;
  current: boolean;
  haveData: boolean;
  onRetry: () => void;
}) {
  const theme = useTheme();
  if (current) {
    return (
      <View style={{ paddingHorizontal: gutter, paddingVertical: 8, borderBottomWidth: 1, borderBottomColor: theme.hairline }}>
        <Txt mono size={13} tone="muted" accessibilityLabel={`Connected to ${host}`}>
          <Txt mono size={13} tone="sage">
            ●
          </Txt>
          {` connected  ${host}`}
        </Txt>
      </View>
    );
  }
  return <Broken host={host} stream={stream} haveData={haveData} onRetry={onRetry} />;
}

function Broken({
  host,
  stream,
  haveData,
  onRetry,
}: {
  host: string;
  stream: StreamStatus;
  haveData: boolean;
  onRetry: () => void;
}) {
  const now = useNow(1000);
  const { phase, lastByteAt, retryAt, error } = stream;
  const old = haveData && lastByteAt !== null ? `What you see is ${age(now - lastByteAt)} old.` : null;
  const wait = retryAt === null ? 0 : Math.max(0, Math.ceil((retryAt - now) / 1000));

  const headline =
    phase === 'waiting'
      ? `Disconnected. Trying again in ${wait}s.`
      : phase === 'stopped'
        ? 'The server refused this connection.'
        : phase === 'live'
          ? 'Connected. Waiting for the first report.'
          : `Connecting to ${host}…`;

  return (
    <Note
      tone={phase === 'stopped' ? 'orange' : 'yellow'}
      action={phase === 'waiting' || phase === 'stopped' ? <Button kind="quiet" label="Retry" onPress={onRetry} /> : null}
    >
      <Txt size={14} bold>
        {headline}
      </Txt>
      {old ? <Txt size={14}>{old}</Txt> : null}
      {error ? (
        <Txt size={13} tone="muted">
          {visible(`${host}: ${error}`)}
        </Txt>
      ) : null}
    </Note>
  );
}
