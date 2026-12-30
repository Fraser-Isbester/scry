// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { visible } from './visible.ts';

export type LineKind = 'add' | 'remove' | 'hunk' | 'context';

export interface ChangeRun {
  kind: LineKind;
  /** Number of the first line, from 1. */
  from: number;
  lines: string[];
}

export interface Change {
  /** Runs of like lines. Every line is in one of them, with its sign. */
  runs: ChangeRun[];
  lineCount: number;
  /** All of it is unified diff, perhaps under a heading for each object. */
  isDiff: boolean;
  added: number;
  removed: number;
  /** The lines the server wrote itself: not in a hunk, not the YAML of a new object. */
  said: string[];
}

const hunk = /^@@ -\d+(,\d+)? \+\d+(,\d+)? @@/;

/**
 * Reads what an approval would do. Most of it is not a diff: a scale, a delete
 * and an exec are described in words, a new object is YAML, and a set lists
 * its changes before it shows each. So a sign only counts inside a hunk; the
 * "- " of a YAML list is not a removal.
 */
export function parseChange(text: string): Change {
  const lines = visible(text).split('\n');
  if (lines.at(-1) === '') lines.pop();
  const change: Change = { runs: [], lineCount: lines.length, isDiff: false, added: 0, removed: 0, said: [] };
  let where: 'words' | 'hunk' | 'object' = 'words';
  let hunks = 0;
  let other = 0;

  lines.forEach((line, i) => {
    const next = lines[i + 1] ?? '';
    const fileHeader =
      (line.startsWith('--- ') && next.startsWith('+++ ') && hunk.test(lines[i + 2] ?? '')) ||
      (line.startsWith('+++ ') && (lines[i - 1] ?? '').startsWith('--- ') && hunk.test(next));
    let kind: LineKind = 'context';
    if (hunk.test(line)) {
      kind = 'hunk';
      where = 'hunk';
      hunks++;
    } else if (fileHeader || line.startsWith('== ')) {
      where = 'words';
      if (!fileHeader) change.said.push(line);
    } else if (where === 'hunk' && (line === '' || /^[ +\-\\]/.test(line))) {
      if (line.startsWith('+')) {
        kind = 'add';
        change.added++;
      } else if (line.startsWith('-')) {
        kind = 'remove';
        change.removed++;
      }
    } else if (line !== '') {
      if (line !== 'no change') other++;
      if (where === 'hunk') where = 'words';
      if (where === 'words') change.said.push(line);
      if (line === 'new object:') where = 'object';
    }

    const last = change.runs.at(-1);
    if (last?.kind === kind) last.lines.push(line);
    else change.runs.push({ kind, from: i + 1, lines: [line] });
  });

  change.isDiff = hunks > 0 && other === 0;
  return change;
}
