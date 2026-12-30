// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { ClusterHealth, ClusterStatus, FleetStatus } from '../api/types.ts';

export interface ClusterRow {
  context: string;
  /** Null when the fleet includes this context but the server reported nothing on it. */
  status: ClusterStatus | null;
  healthy: boolean;
}

const order: Record<ClusterHealth, number> = {
  CLUSTER_HEALTH_OFFLINE: 0,
  CLUSTER_HEALTH_UNSPECIFIED: 1,
  CLUSTER_HEALTH_STALE: 2,
  CLUSTER_HEALTH_SYNCING: 3,
  CLUSTER_HEALTH_LIVE: 4,
};

const rank = (r: ClusterRow) => {
  if (r.status === null) return order.CLUSTER_HEALTH_UNSPECIFIED;
  // A live cluster that still reports an error belongs with the troubled ones.
  return r.healthy ? 5 : order[r.status.health];
};

/** By context alone: a cluster's name can be the context name of another. */
export const statusOf = (known: ClusterStatus[], context: string) => known.find((c) => c.context === context);

/** Every context of the fleet, the troubled ones first. None is left out. */
export function clusterRows(fleet: FleetStatus): ClusterRow[] {
  const rows: ClusterRow[] = fleet.clusters.map((status) => ({
    context: status.context,
    status,
    healthy: status.health === 'CLUSTER_HEALTH_LIVE' && status.lastError === '',
  }));
  const reported = new Set(rows.map((r) => r.context));
  for (const context of fleet.contexts) {
    if (!reported.has(context)) rows.push({ context, status: null, healthy: false });
  }
  return rows.sort((a, b) => rank(a) - rank(b) || a.context.localeCompare(b.context));
}

/** "3 live · 1 stale · 1 offline", worst last so the healthy count reads first. */
export function fleetTally(rows: readonly ClusterRow[]): string {
  const words: [string, (r: ClusterRow) => boolean][] = [
    ['live', (r) => r.status?.health === 'CLUSTER_HEALTH_LIVE'],
    ['syncing', (r) => r.status?.health === 'CLUSTER_HEALTH_SYNCING'],
    ['stale', (r) => r.status?.health === 'CLUSTER_HEALTH_STALE'],
    ['offline', (r) => r.status?.health === 'CLUSTER_HEALTH_OFFLINE'],
    ['not reported', (r) => r.status === null || r.status.health === 'CLUSTER_HEALTH_UNSPECIFIED'],
  ];
  return words
    .map(([word, match]) => [rows.filter(match).length, word] as const)
    .filter(([n]) => n > 0)
    .map(([n, word]) => `${n} ${word}`)
    .join(' · ');
}
