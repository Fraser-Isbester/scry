// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

/** How long ago, in the units a person on call thinks in. */
export function age(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 48) return m % 60 && h < 10 ? `${h}h ${m % 60}m` : `${h}h`;
  return `${Math.floor(h / 24)}d`;
}

export function ageSince(iso: string | null, now: number): string | null {
  if (iso === null) return null;
  const t = Date.parse(iso);
  // A timestamp ahead of this phone's clock is skew, not the future.
  return Number.isNaN(t) ? null : age(now - t);
}
