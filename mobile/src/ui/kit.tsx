// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { ReactNode } from 'react';
import { ActivityIndicator, Pressable, Text, type TextProps, TextInput, type TextInputProps, View } from 'react-native';

import { gutter, mono, type Theme, touch, useTheme } from './theme.ts';

type Tone = 'text' | 'bright' | 'muted' | 'steel' | 'sage' | 'yellow' | 'orange' | 'onFill';

export interface TxtProps extends TextProps {
  tone?: Tone;
  size?: number;
  mono?: boolean;
  bold?: boolean;
}

export function Txt({ tone = 'text', size = 15, mono: isMono, bold, style, ...rest }: TxtProps) {
  const theme = useTheme();
  return (
    <Text
      {...rest}
      style={[
        {
          color: theme[tone],
          fontSize: size,
          lineHeight: Math.round(size * 1.42),
          fontFamily: isMono ? mono : undefined,
          fontWeight: bold ? '600' : '400',
        },
        style,
      ]}
    />
  );
}

export function Button({
  label,
  onPress,
  kind = 'plain',
  disabled,
  busy,
  hint,
  grow,
}: {
  label: string;
  onPress: () => void;
  kind?: 'primary' | 'plain' | 'danger' | 'quiet';
  disabled?: boolean;
  busy?: boolean;
  hint?: string;
  grow?: boolean;
}) {
  const theme = useTheme();
  const off = disabled || busy;
  const filled = kind === 'primary' && !off;
  const tone: Tone = off ? 'muted' : filled ? 'onFill' : kind === 'danger' ? 'orange' : kind === 'quiet' ? 'steel' : 'bright';
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={hint}
      accessibilityState={{ disabled: !!off, busy: !!busy }}
      disabled={off}
      onPress={onPress}
      style={({ pressed }) => ({
        minHeight: touch,
        minWidth: touch,
        flexGrow: grow ? 1 : 0,
        flexShrink: 1,
        flexDirection: 'row',
        gap: 8,
        alignItems: 'center',
        justifyContent: 'center',
        paddingVertical: 10,
        paddingHorizontal: kind === 'quiet' ? 8 : 16,
        backgroundColor: filled ? theme.fill : pressed ? theme.pressed : kind === 'quiet' ? undefined : theme.raised,
        borderWidth: kind === 'quiet' ? 0 : 1,
        borderColor: filled ? theme.fill : kind === 'danger' && !off ? theme.orange : theme.line,
        opacity: filled && pressed ? 0.8 : 1,
      })}
    >
      {busy ? <ActivityIndicator size="small" color={theme.muted} /> : null}
      <Txt tone={tone} bold style={{ textAlign: 'center', flexShrink: 1 }}>
        {label}
      </Txt>
    </Pressable>
  );
}

/** A heading set into a rule, the way the terminal titles its panes. */
export function PaneTitle({ title, detail, tone = 'steel' }: { title: string; detail?: string; tone?: Tone }) {
  const theme = useTheme();
  return (
    <View accessibilityRole="header" style={{ paddingHorizontal: gutter, paddingTop: 24, paddingBottom: 6 }}>
      <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
        <Txt mono bold size={14} tone={tone} style={{ flexShrink: 1 }}>
          {title}
        </Txt>
        <View style={{ flex: 1, minWidth: 12, height: 1, backgroundColor: theme.line }} />
      </View>
      {detail ? (
        <Txt mono size={13} tone="muted">
          {detail}
        </Txt>
      ) : null}
    </View>
  );
}

export type NoteTone = 'steel' | 'yellow' | 'orange' | 'sage' | 'muted';

/** A message with a mark on its left edge. The words carry it; colour only helps. */
export function Note({ tone, children, action }: { tone: NoteTone; children: ReactNode; action?: ReactNode }) {
  const theme = useTheme();
  return (
    <View
      accessibilityLiveRegion="polite"
      style={{
        flexDirection: 'row',
        flexWrap: 'wrap',
        alignItems: 'center',
        columnGap: 8,
        borderLeftWidth: 3,
        borderLeftColor: theme[tone],
        backgroundColor: theme.surface,
        paddingLeft: 12,
        paddingRight: 8,
        paddingVertical: 8,
      }}
    >
      <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 200 }}>
        {typeof children === 'string' ? <Txt size={14}>{children}</Txt> : children}
      </View>
      {action}
    </View>
  );
}

export function Tag({ label, tone = 'muted', a11y }: { label: string; tone?: Tone; a11y?: string }) {
  const theme = useTheme();
  return (
    <View
      accessible
      accessibilityLabel={a11y ?? label}
      style={{ borderWidth: 1, borderColor: theme[tone], paddingHorizontal: 5, paddingVertical: 1 }}
    >
      <Txt mono size={12} tone={tone}>
        {label}
      </Txt>
    </View>
  );
}

export function Field({ label, help, error, ...input }: TextInputProps & { label: string; help?: string; error?: string | null }) {
  const theme = useTheme();
  return (
    <View style={{ gap: 6 }}>
      <Txt size={14} tone="muted">
        {label}
      </Txt>
      <TextInput
        accessibilityLabel={label}
        accessibilityHint={error ?? help}
        placeholderTextColor={theme.muted}
        selectionColor={theme.steel}
        {...input}
        style={[inputStyle(theme), error ? { borderColor: theme.orange } : null, input.style]}
      />
      {error ? (
        <Txt size={14} tone="orange" accessibilityLiveRegion="polite">
          {error}
        </Txt>
      ) : help ? (
        <Txt size={13} tone="muted">
          {help}
        </Txt>
      ) : null}
    </View>
  );
}

export function inputStyle(theme: Theme) {
  return {
    minHeight: touch + 4,
    borderWidth: 1,
    borderColor: theme.line,
    backgroundColor: theme.surface,
    color: theme.bright,
    // iOS Safari and small text fields zoom below 16.
    fontSize: 16,
    paddingHorizontal: 12,
    paddingVertical: 10,
  } as const;
}
