// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { ScrollView, View } from 'react-native';

import { visible } from '../text/visible.ts';
import { parseMarkdown, type Span } from '../transcript/markdown.ts';
import { Txt } from './kit.tsx';
import { useTheme } from './theme.ts';

export function Markdown({ text }: { text: string }) {
  const theme = useTheme();
  return (
    <View style={{ gap: 8 }}>
      {parseMarkdown(visible(text)).map((block, i) => {
        switch (block.kind) {
          case 'code':
            return (
              <ScrollView key={i} horizontal style={{ backgroundColor: theme.surface }} contentContainerStyle={{ padding: 10 }}>
                <Txt mono size={13} selectable>
                  {block.text}
                </Txt>
              </ScrollView>
            );
          case 'heading':
            return (
              <Txt key={i} bold tone="bright" selectable>
                <Spans spans={block.spans} />
              </Txt>
            );
          case 'bullet':
            return (
              <View key={i} style={{ flexDirection: 'row', gap: 8, paddingLeft: block.indent * 16 }}>
                <Txt tone="muted">{block.marker}</Txt>
                <Txt selectable style={{ flex: 1 }}>
                  <Spans spans={block.spans} />
                </Txt>
              </View>
            );
          case 'text':
            return (
              <Txt key={i} selectable>
                <Spans spans={block.spans} />
              </Txt>
            );
        }
      })}
    </View>
  );
}

function Spans({ spans }: { spans: Span[] }) {
  const theme = useTheme();
  return spans.map((s, i) => {
    if (s.style === 'code') {
      return (
        <Txt key={i} mono size={14} style={{ backgroundColor: theme.raised }}>
          {s.text}
        </Txt>
      );
    }
    return s.style === 'bold' ? (
      <Txt key={i} bold tone="bright">
        {s.text}
      </Txt>
    ) : (
      s.text
    );
  });
}
