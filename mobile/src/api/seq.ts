// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

/**
 * Orders two uint64 decimal strings. A plain string compare puts "10" before
 * "9", and a Number loses digits past 2^53.
 */
export function compareSeq(a: string, b: string): number {
  const x = canonical(a);
  const y = canonical(b);
  if (x.length !== y.length) return x.length < y.length ? -1 : 1;
  if (x === y) return 0;
  return x < y ? -1 : 1;
}

function canonical(seq: string): string {
  return seq.replace(/^0+(?=\d)/, '');
}
