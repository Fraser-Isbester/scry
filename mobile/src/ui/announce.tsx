// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useEffect, useRef } from 'react';
import { AccessibilityInfo, Platform } from 'react-native';

import { type Link, linkNews, linkOf } from '../fleet/link.ts';
import { usePaired } from '../state/app.tsx';

/** For VoiceOver, which has no live regions. Android reads those by itself. */
function announce(message: string): void {
  if (Platform.OS !== 'ios') return;
  // Queued, or it would lose to the focus moving when a button goes away.
  AccessibilityInfo.announceForAccessibilityWithOptions(message, { queue: true });
}

/** Reads a message out when it changes. What is there from the start is not news. */
export function useAnnounce(message: string | null): void {
  const last = useRef(message);
  useEffect(() => {
    if (message === last.current) return;
    last.current = message;
    if (message) announce(message);
  }, [message]);
}

/** Here once for the app: several screens show the connection at the same time. */
export function ConnectionNews() {
  const { feed } = usePaired();
  useEffect(() => {
    let link: Link = 'starting';
    return feed.subscribe(() => {
      const now = linkOf(link, feed.get());
      const news = linkNews(link, now);
      link = now;
      if (news) announce(news);
    });
  }, [feed]);
  return null;
}
