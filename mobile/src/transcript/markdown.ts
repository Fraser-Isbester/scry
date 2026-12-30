// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Just enough markdown to make an agent's answer readable: fenced code,
// headings, list bullets, inline code and bold. Everything else stays as
// typed. Links are deliberately not recognised: the text is untrusted, and a
// link would hide where it leads.

export type Span = { style: 'plain' | 'bold' | 'code'; text: string };
export type Block =
  | { kind: 'code'; text: string }
  | { kind: 'text'; spans: Span[] }
  | { kind: 'heading'; spans: Span[] }
  | { kind: 'bullet'; marker: string; indent: number; spans: Span[] };

export function parseMarkdown(text: string): Block[] {
  const blocks: Block[] = [];
  let para: string[] = [];
  let code: string[] | null = null;
  const flush = () => {
    if (para.length > 0) blocks.push({ kind: 'text', spans: parseSpans(para.join('\n')) });
    para = [];
  };

  for (const line of text.split('\n')) {
    if (/^\s*```/.test(line)) {
      if (code === null) {
        flush();
        code = [];
      } else {
        blocks.push({ kind: 'code', text: code.join('\n') });
        code = null;
      }
      continue;
    }
    if (code !== null) {
      code.push(line);
      continue;
    }
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    const bullet = /^(\s*)([-*]|\d+[.)])\s+(.*)$/.exec(line);
    if (heading) {
      flush();
      blocks.push({ kind: 'heading', spans: parseSpans(heading[1]!) });
    } else if (bullet) {
      flush();
      const marker = /\d/.test(bullet[2]!) ? bullet[2]! : '•';
      const indent = Math.min(3, Math.floor(bullet[1]!.length / 2));
      blocks.push({ kind: 'bullet', marker, indent, spans: parseSpans(bullet[3]!) });
    } else if (line.trim() === '') {
      flush();
    } else {
      para.push(line);
    }
  }
  flush();
  // An unclosed fence is normal while an answer is still streaming.
  if (code !== null) blocks.push({ kind: 'code', text: code.join('\n') });
  return blocks;
}

export function parseSpans(text: string): Span[] {
  const spans: Span[] = [];
  const pattern = /`([^`\n]+)`|\*\*([^*\n]+)\*\*/g;
  let last = 0;
  for (const m of text.matchAll(pattern)) {
    if (m.index > last) spans.push({ style: 'plain', text: text.slice(last, m.index) });
    spans.push(m[1] !== undefined ? { style: 'code', text: m[1] } : { style: 'bold', text: m[2]! });
    last = m.index + m[0].length;
  }
  if (last < text.length) spans.push({ style: 'plain', text: text.slice(last) });
  return spans;
}
