// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import type { PendingApproval } from '../api/types.ts';
import { parseChange } from '../text/change.ts';
import { visible } from '../text/visible.ts';

// Verbs, also the parts of an external tool's name: "force_delete", "deletePod".
const removes =
  /^(delet|remov|drain|evict|kill|prun|purg|destroy|terminat|uninstall|wipe|truncat|rollback|revok|drop|stop|shutdown|reset|rm$|del$)/;

// The same in the server's own sentences, but not inside a name such as
// "shop/drain-cleaner". No "stop": every listing of a set says that a failure
// stops the later changes.
const saysRemoves =
  /(?<![\w./-])(delet|remov|drain|evict|kill|prun|purg|destroy|terminat|uninstall|wip|truncat|rollback|revok)(e|es|ed|s|ing)?(?![\w/-])/i;

// "exec in ns/pod: …" of one change, "2 exec" where a set is counted.
const saysExec = /(^|\d+\. )exec in |(?<![\w./-])\d+ exec(?![\w/-])/;
const saysExternal = /(^|\d+\. )run \S+ of the server /;
const saysZero = /(→|->)\s*0(?![\d.])/;
const setsZero = /^\+\s*replicas:\s*0\s*$/;

const isSet = (a: PendingApproval) => /^\d+ changes?$/.test(a.object);

/**
 * What to be careful about, in full sentences; empty when nothing stands out.
 * The server labels a mixed set only "change", so its summary and its listing
 * are read too. A warning too many costs a second look; one too few costs more.
 */
export function warnings(a: PendingApproval): string[] {
  const verb = a.verb.replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase().split(/[^a-z]+/);
  const { runs, said } = parseChange(a.diff);
  const sentences = [visible(a.summary), ...said];
  const says = (re: RegExp) => sentences.some((s) => re.test(s));
  const one = isSet(a) ? 'At least one of these changes' : 'This';

  const out: string[] = [];
  if (verb.some((v) => removes.test(v)) || says(saysRemoves)) {
    out.push(`${one} removes something that is running or stored.`);
  }
  if (says(/^this deletes everything in the namespace/)) out.push('Everything in the namespace goes with it.');
  if (says(saysZero) || saysZero.test(a.object) || runs.some((r) => r.kind === 'add' && r.lines.some((l) => setsZero.test(l)))) {
    out.push(`${one} scales something to zero, which stops it.`);
  }
  if (verb.includes('exec') || says(saysExec)) {
    out.push(`${one} runs a command in a live container. Nobody checked what the command does.`);
  }
  if (says(saysExternal)) out.push(`${one} runs a tool of another server. Scry could not check what it does.`);
  return out;
}

/** "scale deployment/checkout", or the nearest thing the server gave us. */
export function headline(a: PendingApproval): string {
  // "change 3 changes" says nothing; the summary of a set counts its verbs.
  const vague = isSet(a) || a.verb === 'change' || a.verb === '';
  const named = [a.verb, a.object].filter(Boolean).join(' ');
  return visible((vague && a.summary) || named || a.summary || a.tool || 'a change the server did not describe');
}

export function clusterList(a: PendingApproval): string {
  return a.clusters.length > 0 ? a.clusters.map(visible).join(', ') : 'no cluster named';
}

export interface UnlockPrompt {
  /** iOS shows one text. The cluster comes first, so that a cut cannot take it. */
  sentence: string;
  /** Android cuts a long title, but has room below it. */
  title: string;
  subtitle: string;
  description: string;
}

export function unlockPrompt(a: PendingApproval): UnlockPrompt {
  const what = headline(a);
  const where = a.clusters.length > 3 ? `${a.clusters.length} clusters` : clusterList(a);
  return {
    sentence: `Approve on ${where}: ${what}`,
    title: 'Approve this change?',
    subtitle: `on ${where}`,
    // Repeats the cluster: the passcode screen of older Androids has no subtitle.
    description: `${what}\non ${where}`,
  };
}
