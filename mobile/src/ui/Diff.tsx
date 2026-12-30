// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useMemo } from 'react';
import { ScrollView, View } from 'react-native';

import { diffCounts, diffRuns } from '../text/visible.ts';
import { Txt } from './kit.tsx';
import { useTheme } from './theme.ts';

/** The whole diff, never cut: what is not shown cannot be approved in good faith. */
export function Diff({ text }: { text: string }) {
  const theme = useTheme();
  const runs = useMemo(() => diffRuns(text), [text]);
  const { added, removed } = diffCounts(runs);
  return (
    <View style={{ borderWidth: 1, borderColor: theme.line }}>
      <View style={{ paddingHorizontal: 10, paddingVertical: 5, borderBottomWidth: 1, borderBottomColor: theme.line }}>
        <Txt mono size={12} tone="muted" accessibilityLabel={`Diff: ${added} lines added, ${removed} removed`}>
          {`diff  +${added} -${removed}`}
        </Txt>
      </View>
      <ScrollView horizontal contentContainerStyle={{ minWidth: '100%' }}>
        <View style={{ minWidth: '100%', paddingVertical: 4 }}>
          {runs.map((run, i) => (
            <Txt
              key={i}
              mono
              size={12.5}
              selectable
              tone={run.kind === 'add' ? 'sage' : run.kind === 'remove' ? 'orange' : run.kind === 'hunk' ? 'steel' : 'muted'}
              style={{
                paddingHorizontal: 10,
                backgroundColor: run.kind === 'add' ? theme.addBg : run.kind === 'remove' ? theme.removeBg : undefined,
              }}
            >
              {run.lines.join('\n')}
            </Txt>
          ))}
        </View>
      </ScrollView>
    </View>
  );
}
