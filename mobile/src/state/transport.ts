// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { fetch as expoFetch } from 'expo/fetch';

import type { FetchLike } from '../api/client.ts';

// expo/fetch, because React Native's own fetch cannot stream a response body.
export const transport: FetchLike = (url, init) => expoFetch(url, init);

/** Reports a 401 from any request, so that no screen has to remember to. */
export function noticing401(fetch: FetchLike, onUnauthorized: () => void): FetchLike {
  return async (url, init) => {
    const res = await fetch(url, init);
    if (res.status === 401) onUnauthorized();
    return res;
  };
}
