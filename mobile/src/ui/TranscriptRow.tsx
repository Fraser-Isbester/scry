// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { memo, useState } from 'react';
import { Pressable, ScrollView, View } from 'react-native';

import type { ToolState, TranscriptItem } from '../transcript/reduce.ts';
import { headline, clusterList } from '../approval/wording.ts';
import { modeName } from '../session/rules.ts';
import { visible } from '../text/visible.ts';
import { Diff } from './Diff.tsx';
import { Note, Txt } from './kit.tsx';
import { Markdown } from './Markdown.tsx';
import { gutter, touch, useTheme } from './theme.ts';

/** Items the reducer did not touch keep their identity, so memo skips them. */
export const TranscriptRow = memo(function TranscriptRow({ item }: { item: TranscriptItem }) {
  return <View style={{ paddingHorizontal: gutter, paddingVertical: 7 }}>{body(item)}</View>;
});

function body(item: TranscriptItem) {
  switch (item.kind) {
    case 'user':
      return <Prompt text={item.text} isEvent={item.isEvent} />;
    case 'assistant':
      return (
        <View style={{ gap: 6 }}>
          <Markdown text={item.text} />
          {item.streaming ? (
            <Txt mono size={13} tone="steel" accessibilityLabel="Still writing">
              ▍
            </Txt>
          ) : null}
          {stopNote(item.stopReason)}
        </View>
      );
    case 'thinking':
      return (
        <Fold title={item.streaming ? 'thinking…' : 'thought'} glyph="…" tone="muted">
          <Txt size={14} tone="muted" selectable>
            {visible(item.text)}
          </Txt>
        </Fold>
      );
    case 'tool':
      return <Tool item={item} />;
    case 'approval':
      return <Approval item={item} />;
    case 'error':
      return (
        <Note tone="orange">
          <Txt size={14} bold tone="orange">
            {item.code ? `Failed: ${visible(item.code)}` : 'Failed'}
          </Txt>
          <Txt size={14} selectable>
            {visible(item.text) || 'The server gave no reason.'}
          </Txt>
        </Note>
      );
    case 'notice':
      return (
        <Txt size={14} tone={item.level === 'warn' || item.level === 'warning' ? 'yellow' : 'muted'} selectable>
          {`${item.level || 'info'}: ${visible(item.text)}`}
        </Txt>
      );
    case 'mode':
      return (
        <Txt mono size={13} tone={item.mode === 'AGENT_MODE_SAFETY' ? 'muted' : 'yellow'}>
          {`mode is now ${modeName(item.mode)}`}
        </Txt>
      );
    case 'model':
      return (
        <Txt mono size={13} tone="muted">
          {`model is now ${visible(item.model)}`}
        </Txt>
      );
    case 'closed':
      return (
        <Txt mono size={13} tone="muted">
          {item.reason ? `session closed: ${visible(item.reason)}` : 'session closed'}
        </Txt>
      );
    case 'unknown':
      return (
        <Txt size={14} tone="yellow">
          {`Something happened here that this version of the app cannot show (${visible(item.name)}).`}
        </Txt>
      );
  }
}

function Prompt({ text, isEvent }: { text: string; isEvent: boolean }) {
  const theme = useTheme();
  return (
    <View
      style={{ flexDirection: 'row', gap: 10, backgroundColor: theme.surface, padding: 12 }}
      accessible
      accessibilityLabel={`${isEvent ? 'From a watch' : 'Prompt'}: ${visible(text)}`}
    >
      <Txt mono bold tone={isEvent ? 'steel' : 'yellow'}>
        {isEvent ? '⏲' : '>'}
      </Txt>
      <View style={{ flex: 1 }}>
        {isEvent ? (
          <Txt mono size={13} tone="steel">
            from a watch
          </Txt>
        ) : null}
        <Txt tone="bright" selectable>
          {visible(text)}
        </Txt>
      </View>
    </View>
  );
}

function stopNote(reason: string) {
  const words: Record<string, string> = {
    max_tokens: 'Cut off: the answer reached its length limit.',
    max_steps: 'Stopped: the agent used all the steps it is allowed.',
    refusal: 'The model declined to answer.',
  };
  const text = words[reason];
  return text ? (
    <Txt size={14} tone="yellow">
      {text}
    </Txt>
  ) : null;
}

const toolLook: Record<ToolState, { glyph: string; word: string; tone: 'steel' | 'sage' | 'orange' | 'muted' }> = {
  running: { glyph: '◐', word: 'no result yet', tone: 'steel' },
  ok: { glyph: '✓', word: 'done', tone: 'sage' },
  error: { glyph: '✕', word: 'failed', tone: 'orange' },
  abandoned: { glyph: '–', word: 'no result', tone: 'muted' },
};

function Tool({ item }: { item: Extract<TranscriptItem, { kind: 'tool' }> }) {
  const theme = useTheme();
  const look = toolLook[item.state];
  const args = pretty(item.args);
  return (
    <Fold title={visible(item.name) || 'a tool'} glyph={look.glyph} word={look.word} tone={look.tone}>
      {args ? (
        <ScrollView horizontal>
          <Txt mono size={12.5} tone="steel" selectable>
            {args}
          </Txt>
        </ScrollView>
      ) : null}
      {item.output ? (
        <ScrollView horizontal style={{ backgroundColor: theme.surface }} contentContainerStyle={{ padding: 10 }}>
          <Txt mono size={12.5} selectable>
            {visible(item.output)}
          </Txt>
        </ScrollView>
      ) : (
        <Txt size={14} tone="muted">
          {item.state === 'running' ? 'No output yet.' : 'It returned no output.'}
        </Txt>
      )}
    </Fold>
  );
}

function pretty(json: string): string {
  if (json === '' || json === '{}' || json === 'null') return '';
  try {
    return visible(JSON.stringify(JSON.parse(json), null, 2));
  } catch {
    return visible(json);
  }
}

function Approval({ item }: { item: Extract<TranscriptItem, { kind: 'approval' }> }) {
  const { approval, outcome } = item;
  const [glyph, word, tone] = (
    {
      pending: ['▲', 'waiting', 'yellow'],
      withdrawn: ['–', 'never answered', 'muted'],
      APPROVAL_DECISION_APPROVE_ONCE: ['✓', 'approved', 'sage'],
      APPROVAL_DECISION_APPROVE_CONTEXT: ['✓', 'approved, and the cluster trusted from then on', 'yellow'],
      APPROVAL_DECISION_DENY: ['✕', 'denied', 'muted'],
      APPROVAL_DECISION_UNSPECIFIED: ['?', 'answered, but the server did not say how', 'yellow'],
    } as const
  )[outcome];
  return (
    <Fold title={headline(approval)} subtitle={clusterList(approval)} glyph={glyph} word={word} tone={tone}>
      {approval.reason ? <Txt size={14}>{visible(approval.reason)}</Txt> : null}
      {approval.diff.trim() ? <Diff text={approval.diff} /> : <Txt size={14}>{visible(approval.summary) || 'No details.'}</Txt>}
    </Fold>
  );
}

function Fold({
  title,
  subtitle,
  glyph,
  word,
  tone,
  children,
}: {
  title: string;
  subtitle?: string;
  glyph: string;
  word?: string;
  tone: 'steel' | 'sage' | 'orange' | 'muted' | 'yellow';
  children: React.ReactNode;
}) {
  const theme = useTheme();
  const [open, setOpen] = useState(false);
  return (
    <View style={{ borderLeftWidth: 1, borderLeftColor: theme.line }}>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={[title, subtitle, word].filter(Boolean).join(', ')}
        onPress={() => setOpen(!open)}
        style={({ pressed }) => ({
          minHeight: touch,
          paddingVertical: 6,
          paddingLeft: 12,
          flexDirection: 'row',
          alignItems: 'center',
          gap: 10,
          backgroundColor: pressed ? theme.pressed : undefined,
        })}
      >
        <Txt mono size={14} tone={tone}>
          {glyph}
        </Txt>
        <View style={{ flex: 1 }}>
          <Txt mono size={14}>
            {title}
          </Txt>
          {subtitle ? (
            <Txt mono size={12.5} tone="muted">
              {subtitle}
            </Txt>
          ) : null}
          {word ? (
            <Txt size={13} tone={tone}>
              {word}
            </Txt>
          ) : null}
        </View>
        <Txt mono size={16} tone="muted">
          {open ? '−' : '+'}
        </Txt>
      </Pressable>
      {open ? <View style={{ paddingLeft: 12, paddingBottom: 8, gap: 8 }}>{children}</View> : null}
    </View>
  );
}
