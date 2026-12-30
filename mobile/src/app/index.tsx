// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useRouter } from 'expo-router';
import { useMemo, useState } from 'react';
import { FlatList, Pressable, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type { PendingApproval, SessionSnapshot } from '../api/types.ts';
import { clusterList, headline, warnings } from '../approval/wording.ts';
import { type ClusterRow, clusterRows, fleetTally } from '../fleet/rows.ts';
import { modeName } from '../session/rules.ts';
import { useFeed, usePaired } from '../state/app.tsx';
import { age, ageSince } from '../text/age.ts';
import { visible } from '../text/visible.ts';
import { ClusterItem } from '../ui/ClusterItem.tsx';
import { ConnectionStrip } from '../ui/ConnectionStrip.tsx';
import { Button, PaneTitle, Tag, Txt } from '../ui/kit.tsx';
import { Screen } from '../ui/Screen.tsx';
import { sessionLook } from '../ui/status.ts';
import { gutter, touch, useTheme } from '../ui/theme.ts';
import { useNow } from '../ui/use-now.ts';

/** Healthy clusters past this many fold away; the rest are always listed. */
const foldAfter = 6;

type Row =
  | { key: string; kind: 'title'; title: string; detail?: string; tone?: 'steel' | 'yellow' }
  | { key: string; kind: 'line'; text: string }
  | { key: string; kind: 'approval'; session: SessionSnapshot; approval: PendingApproval }
  | { key: string; kind: 'cluster'; row: ClusterRow }
  | { key: string; kind: 'fold'; label: string }
  | { key: string; kind: 'session'; session: SessionSnapshot };

export default function HomeScreen() {
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const { credentials, access, feed, client } = usePaired();
  const { stream, fleet, sessions, fleetCurrent, sessionsCurrent } = useFeed();
  const [unfolded, setUnfolded] = useState(false);
  const now = useNow(sessionsCurrent && fleetCurrent ? 10_000 : 1000);

  const rows = useMemo<Row[]>(() => {
    const out: Row[] = [];
    // "as of" on each heading, because the strip at the top scrolls away.
    const asOf = stream.lastByteAt === null ? '' : `, as of ${age(now - stream.lastByteAt)} ago`;

    const waiting = (sessions ?? []).filter((s) => s.pendingApproval !== null);
    if (waiting.length > 0) {
      out.push({
        key: 't-approvals',
        kind: 'title',
        tone: 'yellow',
        title: sessionsCurrent ? `needs you [${waiting.length}]` : `needed you [${waiting.length}]`,
        detail: sessionsCurrent ? undefined : asOf.slice(2),
      });
      for (const session of waiting) {
        out.push({ key: `a-${session.sessionId}`, kind: 'approval', session, approval: session.pendingApproval! });
      }
    }

    const clusters = fleet ? clusterRows(fleet) : [];
    out.push({
      key: 't-fleet',
      kind: 'title',
      title: fleet ? `fleet [${clusters.length}]` : 'fleet',
      detail: fleet ? fleetTally(clusters) + (fleetCurrent ? '' : asOf) : undefined,
    });
    if (fleet === null) out.push({ key: 'l-fleet', kind: 'line', text: 'Not loaded yet.' });
    else if (clusters.length === 0) out.push({ key: 'l-fleet', kind: 'line', text: 'The server holds no clusters.' });
    const healthy = clusters.filter((c) => c.healthy);
    const fold = !unfolded && healthy.length > foldAfter;
    for (const row of clusters) {
      if (fold && row.healthy) continue;
      out.push({ key: `c-${row.context}`, kind: 'cluster', row });
    }
    if (fold) out.push({ key: 'f-fleet', kind: 'fold', label: `Show ${healthy.length} live clusters` });

    out.push({
      key: 't-sessions',
      kind: 'title',
      title: sessions ? `sessions [${sessions.length}]` : 'sessions',
      detail: sessions && !sessionsCurrent ? asOf.slice(2) : undefined,
    });
    if (sessions === null) out.push({ key: 'l-sessions', kind: 'line', text: 'Not loaded yet.' });
    else if (sessions.length === 0) out.push({ key: 'l-sessions', kind: 'line', text: 'No open sessions.' });
    for (const session of sessions ?? []) out.push({ key: `s-${session.sessionId}`, kind: 'session', session });
    return out;
  }, [fleet, sessions, fleetCurrent, sessionsCurrent, unfolded, now, stream.lastByteAt]);

  const open = (id: string) => router.push({ pathname: '/session/[id]', params: { id } });

  return (
    <Screen
      title={
        <Txt accessibilityRole="header" mono bold size={18} tone="bright">
          <Txt mono bold size={18} tone="yellow">
            ◉
          </Txt>
          {' scry'}
        </Txt>
      }
      right={
        <>
          {access === 'operator' ? <Button kind="quiet" label="New" hint="Start an agent session" onPress={() => router.push('/new')} /> : null}
          <Button kind="quiet" label="Settings" onPress={() => router.push('/settings')} />
        </>
      }
    >
      <ConnectionStrip
        host={credentials.host}
        stream={stream}
        current={fleetCurrent && sessionsCurrent}
        haveData={fleet !== null || sessions !== null}
        onRetry={() => feed.retryNow()}
      />
      <FlatList
        data={rows}
        keyExtractor={(row) => row.key}
        contentContainerStyle={{ paddingBottom: 24 + insets.bottom }}
        renderItem={({ item }) => {
          switch (item.kind) {
            case 'title':
              return <PaneTitle title={item.title} detail={item.detail} tone={item.tone} />;
            case 'line':
              return (
                <Txt tone="muted" style={{ paddingHorizontal: gutter, paddingVertical: 8 }}>
                  {item.text}
                </Txt>
              );
            case 'approval':
              return (
                <ApprovalRow
                  session={item.session}
                  approval={item.approval}
                  current={sessionsCurrent}
                  now={now}
                  onPress={() => open(item.session.sessionId)}
                />
              );
            case 'cluster':
              return (
                <ClusterItem
                  row={item.row}
                  current={fleetCurrent}
                  now={now}
                  redial={access === 'operator' ? client.redial : null}
                />
              );
            case 'fold':
              return (
                <View style={{ paddingHorizontal: 8, alignItems: 'flex-start' }}>
                  <Button kind="quiet" label={item.label} onPress={() => setUnfolded(true)} />
                </View>
              );
            case 'session':
              return (
                <SessionRow
                  session={item.session}
                  current={sessionsCurrent}
                  now={now}
                  onPress={() => open(item.session.sessionId)}
                />
              );
          }
        }}
      />
    </Screen>
  );
}

function ApprovalRow({
  session,
  approval,
  current,
  now,
  onPress,
}: {
  session: SessionSnapshot;
  approval: PendingApproval;
  current: boolean;
  now: number;
  onPress: () => void;
}) {
  const theme = useTheme();
  const since = ageSince(session.updatedAt, now);
  const what = headline(approval);
  const where = clusterList(approval);
  const careful = warnings(approval);
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[
        `${current ? 'Needs approval' : 'Not current. Needed approval when last connected'}: ${what} on ${where}.`,
        ...careful,
        `Session ${visible(session.title || 'Untitled session')}`,
      ].join(' ')}
      accessibilityHint="Opens the full change, where you can approve or deny it"
      onPress={onPress}
      style={({ pressed }) => ({
        marginHorizontal: gutter,
        marginTop: 6,
        padding: 12,
        gap: 4,
        borderLeftWidth: 4,
        borderLeftColor: current ? theme.fill : theme.line,
        backgroundColor: pressed ? theme.pressed : theme.surface,
      })}
    >
      <Txt mono bold size={16} tone={careful.length > 0 ? 'orange' : 'bright'}>
        {what}
      </Txt>
      <Txt mono size={14}>{`on ${where}`}</Txt>
      {approval.reason ? (
        <Txt size={14} tone="muted" numberOfLines={2}>
          {visible(approval.reason)}
        </Txt>
      ) : null}
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', justifyContent: 'space-between', columnGap: 12, paddingTop: 4 }}>
        <Txt size={13} tone="muted" style={{ flexShrink: 1 }}>
          {[visible(session.title), since && `${since} ago`].filter(Boolean).join(' · ')}
        </Txt>
        <Txt size={14} bold tone="steel">
          Review ›
        </Txt>
      </View>
    </Pressable>
  );
}

function SessionRow({
  session,
  current,
  now,
  onPress,
}: {
  session: SessionSnapshot;
  current: boolean;
  now: number;
  onPress: () => void;
}) {
  const theme = useTheme();
  const look = sessionLook(session.status);
  const since = ageSince(session.updatedAt, now);
  const title = visible(session.title || 'Untitled session');
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${title}, ${current ? '' : 'was '}${look.word}${session.unread ? ', unread' : ''}`}
      onPress={onPress}
      style={({ pressed }) => ({
        minHeight: touch,
        flexDirection: 'row',
        gap: 12,
        paddingHorizontal: gutter,
        paddingVertical: 10,
        borderBottomWidth: 1,
        borderBottomColor: theme.hairline,
        backgroundColor: pressed ? theme.pressed : undefined,
      })}
    >
      <Txt mono tone={current ? look.tone : 'muted'}>
        {look.glyph}
      </Txt>
      <View style={{ flex: 1, gap: 2 }}>
        <View style={{ flexDirection: 'row', gap: 8, alignItems: 'flex-start' }}>
          <Txt bold={session.unread} tone={session.unread ? 'bright' : 'text'} style={{ flex: 1 }} numberOfLines={2}>
            {title}
          </Txt>
          {session.unread ? <Tag label="new" tone="steel" a11y="Unread" /> : null}
          {session.mode === 'AGENT_MODE_SAFETY' ? null : (
            <Tag
              label={session.mode === 'AGENT_MODE_UNSPECIFIED' ? 'mode ?' : modeName(session.mode)}
              tone={session.mode === 'AGENT_MODE_DANGER' ? 'orange' : 'yellow'}
            />
          )}
        </View>
        {session.summary && session.summary !== session.title ? (
          <Txt size={14} tone="muted" numberOfLines={2}>
            {visible(session.summary)}
          </Txt>
        ) : null}
        <Txt mono size={13} tone={current ? look.tone : 'muted'}>
          {`${current ? '' : 'was '}${look.word}`}
          {since ? <Txt mono size={13} tone="muted">{` · ${since} ago`}</Txt> : null}
        </Txt>
      </View>
    </Pressable>
  );
}
