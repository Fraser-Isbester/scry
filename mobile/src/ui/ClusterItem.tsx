// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useState } from 'react';
import { View } from 'react-native';

import { ApiError, messageOf } from '../api/errors.ts';
import type { ClusterStatus } from '../api/types.ts';
import type { ClusterRow } from '../fleet/rows.ts';
import { ageSince } from '../text/age.ts';
import { visible } from '../text/visible.ts';
import { useAnnounce } from './announce.tsx';
import { Button, Tag, Txt } from './kit.tsx';
import { clusterLook } from './status.ts';
import { gutter, useTheme } from './theme.ts';

export function ClusterItem({
  row,
  current,
  now,
  redial,
}: {
  row: ClusterRow;
  current: boolean;
  now: number;
  /** Null when this phone may not redial. */
  redial: ((context: string) => Promise<ClusterStatus>) | null;
}) {
  const theme = useTheme();
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  useAnnounce(result);
  const { status } = row;
  const look = clusterLook(status?.health ?? null);
  const synced = ageSince(status?.lastSync ?? null, now);

  const dial = async () => {
    if (redial === null) return;
    setBusy(true);
    setResult(null);
    try {
      const after = await redial(row.context);
      const word = clusterLook(after.health).word;
      setResult(`Redialled: ${word}${after.lastError ? `, ${visible(after.lastError)}` : ''}`);
    } catch (err) {
      setResult(
        err instanceof ApiError ? `Redial failed: ${visible(err.message)}` : `No answer to the redial: ${visible(messageOf(err))}`,
      );
    } finally {
      setBusy(false);
    }
  };

  const facts = [
    `${current ? '' : 'was '}${look.word}`,
    status?.serverVersion && visible(status.serverVersion),
    !row.healthy && synced && `synced ${synced} ago`,
  ].filter(Boolean);

  return (
    <View
      style={{
        flexDirection: 'row',
        gap: 12,
        paddingLeft: gutter,
        paddingRight: 8,
        paddingVertical: 9,
        borderBottomWidth: 1,
        borderBottomColor: theme.hairline,
      }}
    >
      <Txt mono tone={current ? look.tone : 'muted'} accessibilityElementsHidden importantForAccessibility="no">
        {look.glyph}
      </Txt>
      <View style={{ flex: 1, gap: 2 }}>
        <View style={{ flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', columnGap: 8 }}>
          <Txt mono style={{ flexShrink: 1 }}>
            {visible(row.context)}
          </Txt>
          {status?.readOnly ? <Tag label="RO" a11y="Read only" /> : null}
        </View>
        <Txt mono size={13} tone={current && !row.healthy ? look.tone : 'muted'}>
          {facts.join(' · ')}
        </Txt>
        {status?.lastError ? (
          <Txt size={14} selectable>
            {visible(status.lastError)}
          </Txt>
        ) : null}
        {result ? (
          <Txt size={14} tone="muted" accessibilityLiveRegion="polite">
            {result}
          </Txt>
        ) : null}
      </View>
      {redial !== null && !row.healthy ? (
        <Button kind="quiet" label="Redial" busy={busy} disabled={!current} onPress={() => void dial()} />
      ) : null}
    </View>
  );
}
