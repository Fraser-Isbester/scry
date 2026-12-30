// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useMemo } from 'react';
import { View } from 'react-native';

import { type ChangeRun, parseChange } from '../text/change.ts';
import { Txt } from './kit.tsx';
import { useTheme } from './theme.ts';

/** Past this many lines, one view for each would make the phone stutter. */
const maxRows = 1500;

const spoken = { add: 'Added: ', remove: 'Removed: ', hunk: '', context: '' } as const;

/**
 * All of what would change, never cut: what is not shown cannot be approved in
 * good faith. Long lines wrap rather than run off the side, and the numbers
 * tell a wrapped tail from a line of its own.
 */
export function Diff({ text }: { text: string }) {
  const theme = useTheme();
  const { runs, isDiff, added, removed, lineCount } = useMemo(() => parseChange(text), [text]);
  const digits = String(lineCount).length;
  const number = (run: ChangeRun, i: number) => String(run.from + i).padStart(digits);
  return (
    <View style={{ borderWidth: 1, borderColor: theme.line }}>
      <View style={{ paddingHorizontal: 10, paddingVertical: 5, borderBottomWidth: 1, borderBottomColor: theme.line }}>
        <Txt
          mono
          size={12}
          tone="muted"
          accessibilityLabel={isDiff ? `Diff: ${added} lines added, ${removed} removed` : undefined}
        >
          {isDiff ? `diff  +${added} -${removed}` : 'change'}
        </Txt>
      </View>
      <View style={{ paddingVertical: 4 }}>
        {runs.map((run) => {
          const tone = run.kind === 'add' ? 'sage' : run.kind === 'remove' ? 'orange' : run.kind === 'hunk' ? 'steel' : isDiff ? 'muted' : 'text';
          return (
            <View
              key={run.from}
              accessible
              accessibilityLabel={spoken[run.kind] + run.lines.join('\n')}
              style={{
                paddingHorizontal: 8,
                backgroundColor: run.kind === 'add' ? theme.addBg : run.kind === 'remove' ? theme.removeBg : undefined,
              }}
            >
              {lineCount > maxRows ? (
                <Txt mono size={12.5} selectable tone={tone}>
                  {run.lines.map((line, i) => `${number(run, i)} ${line}`).join('\n')}
                </Txt>
              ) : (
                run.lines.map((line, i) => (
                  <View key={i} style={{ flexDirection: 'row', gap: 8 }}>
                    <Txt mono size={12.5} tone="muted" style={{ flexShrink: 0 }}>
                      {number(run, i)}
                    </Txt>
                    <Txt mono size={12.5} selectable tone={tone} style={{ flex: 1, minWidth: 0 }}>
                      {line || ' '}
                    </Txt>
                  </View>
                ))
              )}
            </View>
          );
        })}
      </View>
    </View>
  );
}
