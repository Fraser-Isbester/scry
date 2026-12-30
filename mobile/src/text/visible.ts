// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

/**
 * Makes untrusted text show what it is. Terminal colour codes are dropped, and
 * characters that are invisible or reorder their neighbours are spelled out:
 * with a bidi override, a diff could read as something other than what would
 * be applied.
 */
export function visible(text: string): string {
  return text
    .replace(/\r\n/g, '\n')
    .replace(ansi, '')
    .replace(hidden, (c) => `⟨U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}⟩`);
}

// CSI and OSC sequences.
// eslint-disable-next-line no-control-regex
const ansi = /\u001b\[[0-?]*[ -/]*[@-~]|\u001b\][^\u0007\u001b]*(?:\u0007|\u001b\\)/g;

// Controls other than tab and newline, soft hyphen, zero-width characters,
// bidi marks, embeddings, overrides and isolates, line separators, BOM.
// Joiners inside emoji (U+200D) are spelled out too: rare in cluster text, and
// not worth an exception that could be used to hide something.
// eslint-disable-next-line no-control-regex
const hidden = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/g;
