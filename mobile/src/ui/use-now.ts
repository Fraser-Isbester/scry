// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useEffect, useState } from 'react';

/** The time, ticking every `everyMs` while the screen is mounted. */
export function useNow(everyMs: number): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(timer);
  }, [everyMs]);
  return now;
}
