// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useEffect, useRef, useState } from 'react';
import { ScrollView, useWindowDimensions, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import type { Decision } from '../api/client.ts';
import type { ClusterStatus, PendingApproval } from '../api/types.ts';
import { decide, type Outcome, sameApproval } from '../approval/decide.ts';
import { clusterList, headline, isDestructive } from '../approval/wording.ts';
import { usePaired } from '../state/app.tsx';
import { hasLock, identify } from '../state/identity.ts';
import { visible } from '../text/visible.ts';
import { Diff } from './Diff.tsx';
import { Button, Note, Txt } from './kit.tsx';
import { clusterLook } from './status.ts';
import { gutter, useTheme } from './theme.ts';

const settleMs = 10_000;

interface Props {
  sessionId: string;
  /** What the server last reported as pending. */
  pending: PendingApproval | null;
  /** Whether that report is current. */
  live: boolean;
  clusters: ClusterStatus[];
}

/**
 * Shows one request and holds on to it. If something else becomes pending the
 * panel says so and waits for a tap, rather than swapping the text above a
 * button that a thumb is already on its way to.
 */
export function ApprovalPanel({ sessionId, pending, live, clusters }: Props) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const window = useWindowDimensions();
  const { client, feed, access } = usePaired();
  const [shown, setShown] = useState<PendingApproval | null>(pending);
  const [busy, setBusy] = useState<Decision | null>(null);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [tall, setTall] = useState(false);
  const locked = useHasLock();
  const inFlight = useRef(false);

  const show = (next: PendingApproval | null) => {
    setShown(next);
    setOutcome(null);
    setTall(false);
  };

  const settled = outcome?.kind === 'recorded';
  useEffect(() => {
    if (busy !== null) return;
    // Nothing on screen to protect: before the first request, or once the
    // server has both recorded an answer and moved on from it.
    if (shown === null && pending !== null) show(pending);
    else if (shown !== null && settled && live && (pending === null || !sameApproval(shown, pending))) show(pending);
  }, [shown, pending, busy, settled, live]);

  if (shown === null) return null;

  const answer = async (decision: Decision, confirmed: boolean) => {
    // State updates land a frame late; two quick taps must not send twice.
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(decision);
    setOutcome(null);
    try {
      setOutcome(
        await decide(shown, decision, { confirmed }, {
          current: () => feed.pending(sessionId),
          settle: () => feed.settle(settleMs),
          identify: () => identify(`Approve: ${headline(shown)} on ${clusterList(shown)}`),
          send: (approvalId, d) => client.resolveApproval(sessionId, approvalId, d),
        }),
      );
    } catch (err) {
      // Only the unlock check can throw, and it runs before anything is sent.
      setOutcome({ kind: 'refused', reason: `This phone could not check who you are: ${String(err)}` });
    } finally {
      inFlight.current = false;
      setBusy(null);
    }
  };

  const replaced = live && !settled && busy === null && (pending === null || !sameApproval(shown, pending));
  const what = headline(shown);
  const confirming = outcome?.kind === 'needsConfirm' && !replaced;

  return (
    <View
      style={{
        maxHeight: tall ? window.height - insets.top - 110 : Math.round(window.height * 0.66),
        flexGrow: tall ? 1 : 0,
        borderTopWidth: 3,
        borderTopColor: theme.fill,
        backgroundColor: theme.bg,
      }}
    >
      <View style={{ flexDirection: 'row', alignItems: 'center', paddingLeft: gutter, paddingRight: 8 }}>
        <Txt accessibilityRole="header" mono bold size={14} tone={replaced || settled ? 'muted' : 'yellow'} style={{ flex: 1 }}>
          {replaced || settled ? '– no longer waiting' : access === 'viewer' ? '▲ waiting for approval' : '▲ needs your approval'}
        </Txt>
        <Button kind="quiet" label={tall ? 'Show less' : 'Full screen'} onPress={() => setTall(!tall)} />
      </View>

      <ScrollView contentContainerStyle={{ paddingHorizontal: gutter, paddingBottom: 14, gap: 12 }}>
        <Txt mono bold size={18} tone={isDestructive(shown) ? 'orange' : 'bright'} selectable>
          {what}
        </Txt>
        {isDestructive(shown) ? (
          <Txt size={14} tone="orange">
            This removes something that is running or stored.
          </Txt>
        ) : null}
        <Clusters names={shown.clusters} known={live ? clusters : null} />
        {shown.reason ? <Labelled label="why" text={shown.reason} /> : null}
        {shown.summary && visible(shown.summary) !== what ? <Labelled label="summary" text={shown.summary} /> : null}
        {shown.diff.trim() ? (
          <Diff text={shown.diff} />
        ) : (
          <Note tone="yellow">The server sent no diff for this change. The lines above are all there is to go on.</Note>
        )}
        {shown.tool ? <Labelled label="tool" text={shown.tool} /> : null}
      </ScrollView>

      <View
        style={{
          borderTopWidth: 1,
          borderTopColor: theme.line,
          paddingHorizontal: gutter,
          paddingTop: 12,
          paddingBottom: 12 + insets.bottom,
          gap: 10,
        }}
      >
        {replaced ? (
          <>
            <Note tone="yellow">{movedOn(pending !== null, outcome)}</Note>
            <Button
              label={pending === null ? 'Close' : 'Show the new request'}
              onPress={() => show(pending)}
            />
          </>
        ) : access === 'viewer' ? (
          <Note tone="steel">This phone is view only, so it cannot answer. Use the desktop or an operator phone.</Note>
        ) : confirming ? (
          <>
            <Note tone="yellow">
              {`This phone has no passcode, face or fingerprint set up, so nothing proves it is you. Approve anyway? ${what} on ${clusterList(shown)}.`}
            </Note>
            <Actions>
              <Button grow label="Go back" onPress={() => setOutcome(null)} />
              <Button
                grow
                kind="primary"
                label="Yes, approve"
                disabled={!live}
                onPress={() => void answer('approve', true)}
              />
            </Actions>
          </>
        ) : settled ? (
          <Note tone="sage">
            {outcome.decision === 'approve'
              ? 'Approved. The server recorded it.'
              : 'Denied. The server recorded it.'}
          </Note>
        ) : (
          <>
            {!live ? (
              <Note tone="yellow">Not connected, so this may be out of date. It can be answered once the connection is back.</Note>
            ) : outcome ? (
              <Result outcome={outcome} />
            ) : null}
            <Actions>
              <Button
                grow
                label="Deny"
                busy={busy === 'deny'}
                disabled={!live || busy !== null}
                hint="Tells the agent not to make this change"
                onPress={() => void answer('deny', false)}
              />
              <Button
                grow
                kind="primary"
                label={busy === 'approve' ? 'Approving…' : 'Approve once'}
                busy={busy === 'approve'}
                disabled={!live || busy !== null}
                hint={`${what} on ${clusterList(shown)}`}
                onPress={() => void answer('approve', false)}
              />
            </Actions>
            {locked === false && live ? (
              <Txt size={13} tone="muted">
                This phone has no lock set up. Approving will ask you to confirm instead.
              </Txt>
            ) : null}
          </>
        )}
      </View>
    </View>
  );
}

function Actions({ children }: { children: React.ReactNode }) {
  return <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 10 }}>{children}</View>;
}

function Labelled({ label, text }: { label: string; text: string }) {
  return (
    <View style={{ gap: 2 }}>
      <Txt mono size={13} tone="muted">
        {label}
      </Txt>
      <Txt selectable>{visible(text)}</Txt>
    </View>
  );
}

function Clusters({ names, known }: { names: string[]; known: ClusterStatus[] | null }) {
  if (names.length === 0) {
    return <Note tone="orange">The server did not say which cluster this changes.</Note>;
  }
  return (
    <View style={{ gap: 2 }}>
      <Txt mono size={13} tone="muted">
        {names.length === 1 ? 'on 1 cluster' : `on ${names.length} clusters`}
      </Txt>
      {names.map((name) => {
        const status = known?.find((c) => c.context === name || c.clusterName === name);
        const look = clusterLook(status?.health ?? null);
        return (
          <Txt key={name} mono selectable>
            {visible(name)}
            {known === null ? null : (
              <Txt mono size={13} tone={look.tone}>
                {`  ${look.glyph} ${look.word}`}
              </Txt>
            )}
          </Txt>
        );
      })}
    </View>
  );
}

/** Explains a request that is gone or replaced, without claiming more than is known. */
function movedOn(another: boolean, outcome: Outcome | null): string {
  if (outcome?.kind === 'unknown') {
    return another
      ? 'Your answer may have been recorded, but no clear reply came back. Something else is waiting now.'
      : 'This request is no longer waiting. Your answer may be the reason, but no clear reply came back; the conversation shows what was recorded.';
  }
  const how = another
    ? 'The request changed while you were looking at it.'
    : 'This request is no longer waiting: it was answered somewhere else or withdrawn.';
  return outcome?.kind === 'refused'
    ? `${how} The server refused your answer: ${visible(outcome.reason)}.`
    : `${how} Nothing was sent from this phone.`;
}

function Result({ outcome }: { outcome: Outcome }) {
  switch (outcome.kind) {
    case 'cancelled':
      return <Note tone="muted">Not approved: the unlock did not go through. Nothing was sent.</Note>;
    case 'stale':
      return <Note tone="yellow">The connection dropped before this could be sent. Nothing was sent.</Note>;
    case 'refused':
      return <Note tone="orange">{`Not recorded. ${visible(outcome.reason)}`}</Note>;
    case 'unknown':
      return (
        <Note tone="orange">
          {`No clear answer came back (${visible(outcome.reason)}). It may or may not have been recorded. If it is still listed here once connected, it was not.`}
        </Note>
      );
    default:
      return null;
  }
}

function useHasLock(): boolean | null {
  const [locked, setLocked] = useState<boolean | null>(null);
  useEffect(() => {
    let gone = false;
    hasLock().then(
      (v) => !gone && setLocked(v),
      () => {
        // Left unknown; the approve itself reports the problem.
      },
    );
    return () => {
      gone = true;
    };
  }, []);
  return locked;
}
