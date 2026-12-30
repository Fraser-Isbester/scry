// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useIsFocused, useLocalSearchParams } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import { FlatList, View } from 'react-native';

import { ApiError, messageOf } from '../../api/errors.ts';
import type { StreamStatus } from '../../api/stream.ts';
import { canStop, modeName, promptBlock } from '../../session/rules.ts';
import { useFeed, usePaired } from '../../state/app.tsx';
import { type Draft, takeDraft } from '../../state/drafts.ts';
import { useTranscript } from '../../state/use-transcript.ts';
import { visible } from '../../text/visible.ts';
import { useAnnounce } from '../../ui/announce.tsx';
import { ApprovalPanel } from '../../ui/ApprovalPanel.tsx';
import { Composer } from '../../ui/Composer.tsx';
import { ConnectionStrip } from '../../ui/ConnectionStrip.tsx';
import { Button, Note, Tag, Txt } from '../../ui/kit.tsx';
import { Screen } from '../../ui/Screen.tsx';
import { sessionLook } from '../../ui/status.ts';
import { gutter, useTheme } from '../../ui/theme.ts';
import { TranscriptRow } from '../../ui/TranscriptRow.tsx';

export default function SessionScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  // Keyed, so nothing of one session (a draft, a shown approval) can carry
  // over into another.
  return <SessionView key={id} id={id} />;
}

function SessionView({ id }: { id: string }) {
  const theme = useTheme();
  const focused = useIsFocused();
  const { client, credentials, access, feed } = usePaired();
  const { stream, sessions, sessionsCurrent: live, fleet, fleetCurrent } = useFeed();
  const { transcript, status, retry } = useTranscript(client, id);
  const [draft, setDraft] = useState<Draft>(() => takeDraft(id) ?? { text: '', error: null });
  const [stopping, setStopping] = useState(false);
  const [stopNote, setStopNote] = useState<string | null>(null);
  useAnnounce(stopNote);

  const session = sessions?.find((s) => s.sessionId === id);
  const look = session ? sessionLook(session.status) : null;

  // Reading it here is what "read" means, but only when it is truly on screen
  // and truly up to date.
  const unread = session?.unread === true && live && focused && access === 'operator';
  const seq = session?.lastSeq;
  useEffect(() => {
    if (!unread) return;
    client.markRead(id).catch(() => {
      // The dot stays, which is the right thing for it to do.
    });
  }, [unread, seq, client, id]);

  const stop = async () => {
    setStopping(true);
    setStopNote(null);
    try {
      if (!(await client.stop(id))) setStopNote('There was nothing left to stop.');
    } catch (err) {
      setStopNote(
        err instanceof ApiError
          ? `Not stopped: ${visible(err.message)}`
          : `No clear answer came back (${visible(messageOf(err))}). The agent may still be working.`,
      );
    } finally {
      setStopping(false);
    }
  };

  return (
    <Screen
      back
      title={
        <Txt accessibilityRole="header" bold size={16} tone="bright" numberOfLines={2}>
          {visible(session?.title || 'Session')}
        </Txt>
      }
      right={
        canStop(session, access, live) ? (
          <Button kind="danger" label="Stop" busy={stopping} onPress={() => void stop()} />
        ) : null
      }
    >
      {live ? null : (
        <ConnectionStrip
          host={credentials.host}
          stream={stream}
          current={false}
          haveData={sessions !== null}
          onRetry={() => feed.retryNow()}
        />
      )}
      {session && look ? (
        <View
          style={{
            flexDirection: 'row',
            flexWrap: 'wrap',
            alignItems: 'center',
            columnGap: 12,
            rowGap: 4,
            paddingHorizontal: gutter,
            paddingVertical: 8,
            borderBottomWidth: 1,
            borderBottomColor: theme.hairline,
          }}
        >
          <Tag
            label={session.mode === 'AGENT_MODE_UNSPECIFIED' ? 'mode unknown' : modeName(session.mode)}
            a11y={`Mode: ${modeName(session.mode)}`}
            tone={session.mode === 'AGENT_MODE_SAFETY' ? 'sage' : session.mode === 'AGENT_MODE_DANGER' ? 'orange' : 'yellow'}
          />
          {session.autoApproved.length > 0 ? (
            <Tag
              tone="yellow"
              label={`trusts ${session.autoApproved.length}`}
              a11y={visible(`Changes to ${session.autoApproved.join(', ')} apply without asking`)}
            />
          ) : null}
          <Txt mono size={13} tone={live ? look.tone : 'muted'}>
            {live ? `${look.glyph} ${look.word}` : `${look.glyph} was ${look.word}`}
          </Txt>
          {session.writesEnabled ? null : (
            <Txt mono size={13} tone="muted">
              read only
            </Txt>
          )}
          {session.model ? (
            <Txt mono size={13} tone="muted" numberOfLines={1} style={{ flexShrink: 1 }}>
              {visible(session.model)}
            </Txt>
          ) : null}
        </View>
      ) : null}
      {stopNote ? <Note tone="yellow">{stopNote}</Note> : null}

      <Conversation
        items={transcript.items}
        status={status}
        feedLive={live}
        empty={session?.promptCount === 0 && status?.phase === 'live'}
        onRetry={retry}
      />

      <ApprovalPanel
        sessionId={id}
        pending={session?.pendingApproval ?? null}
        live={live}
        clusters={fleetCurrent ? (fleet?.clusters ?? []) : []}
      />
      {session?.pendingApproval ? null : (
        <Composer
          blocked={promptBlock(session, access, live)}
          draft={draft}
          setDraft={setDraft}
          onSend={(text) => client.prompt(id, text)}
        />
      )}
    </Screen>
  );
}

function Conversation({
  items,
  status,
  feedLive,
  empty,
  onRetry,
}: {
  items: ReturnType<typeof useTranscript>['transcript']['items'];
  status: StreamStatus | null;
  feedLive: boolean;
  empty: boolean;
  onRetry: () => void;
}) {
  const list = useRef<FlatList>(null);
  // Follows new text only while the end is in view, so that reading further up
  // is never interrupted.
  const following = useRef(true);
  const lastY = useRef(0);
  const [away, setAway] = useState(false);
  const follow = () => {
    // A frame later, once the list has measured the rows it is to scroll past.
    requestAnimationFrame(() => {
      if (following.current) list.current?.scrollToEnd({ animated: false });
    });
  };
  const broken = status !== null && status.phase !== 'live' && status.phase !== 'connecting';

  return (
    <View style={{ flex: 1, minHeight: 0 }}>
      {/* The strip above already covers the case where the whole server is gone. */}
      {broken && (feedLive || status.phase === 'stopped') ? (
        <Note tone="yellow" action={<Button kind="quiet" label="Retry" onPress={onRetry} />}>
          {`The conversation is not updating: ${visible(status.error ?? 'disconnected')}.`}
        </Note>
      ) : null}
      <FlatList
        ref={list}
        data={items}
        keyExtractor={(item) => item.key}
        renderItem={({ item }) => <TranscriptRow item={item} />}
        contentContainerStyle={{ paddingVertical: 8 }}
        keyboardDismissMode="interactive"
        keyboardShouldPersistTaps="handled"
        scrollEventThrottle={32}
        onScroll={({ nativeEvent: { contentOffset, contentSize, layoutMeasurement } }) => {
          const atEnd = contentOffset.y + layoutMeasurement.height >= contentSize.height - 60;
          // Only moving up means "let me read". New text, or a panel opening
          // below, also leaves the end out of view, but at the same offset.
          if (atEnd) following.current = true;
          else if (contentOffset.y < lastY.current - 1) following.current = false;
          lastY.current = contentOffset.y;
          setAway(!following.current);
        }}
        onContentSizeChange={follow}
        onLayout={follow}
        ListEmptyComponent={
          <Txt tone="muted" style={{ padding: gutter }}>
            {empty ? 'Nothing has been asked yet.' : 'Loading the conversation…'}
          </Txt>
        }
      />
      {away ? (
        <View style={{ position: 'absolute', right: gutter, bottom: 12 }}>
          <Button
            label="↓ Latest"
            onPress={() => {
              following.current = true;
              list.current?.scrollToEnd({ animated: true });
            }}
          />
        </View>
      ) : null}
    </View>
  );
}
