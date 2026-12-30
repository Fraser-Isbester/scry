// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useCallback, useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { ScryClient } from '../api/client.ts';
import { decodeTranscriptEvent } from '../api/decode.ts';
import { ReconnectingStream, type StreamStatus } from '../api/stream.ts';
import type { TranscriptEvent } from '../api/types.ts';
import { applyEvents, emptyTranscript, type Transcript } from '../transcript/reduce.ts';

// Deltas arrive per token. Drawing them at 20 frames a second reads the same
// and leaves the phone cool while a long session is replayed.
const flushMs = 50;

export function useTranscript(client: ScryClient, sessionId: string) {
  const [transcript, setTranscript] = useState<Transcript>(emptyTranscript);
  const [status, setStatus] = useState<StreamStatus | null>(null);
  const streamRef = useRef<ReconnectingStream | null>(null);

  useEffect(() => {
    let applied = emptyTranscript;
    let queue: TranscriptEvent[] = [];
    let timer: ReturnType<typeof setTimeout> | null = null;
    const flush = () => {
      timer = null;
      applied = applyEvents(applied, queue);
      queue = [];
      setTranscript(applied);
    };
    setTranscript(emptyTranscript);

    const stream = new ReconnectingStream({
      open: (signal) => {
        // What is still queued has arrived, so the resume point must cover it.
        if (timer !== null) clearTimeout(timer);
        flush();
        return client.openTranscript(sessionId, applied.lastSeq, signal);
      },
      onEvent: ({ event, data }) => {
        if (event !== 'transcript') return;
        queue.push(decodeTranscriptEvent(JSON.parse(data)));
        timer ??= setTimeout(flush, flushMs);
      },
      onStatus: setStatus,
      // A 401 is handled for the whole app, in the transport. Anything else
      // stays on screen as the stream's error.
      onRefused: () => {},
    });
    streamRef.current = stream;
    if (AppState.currentState !== 'background') stream.resume();
    const sub = AppState.addEventListener('change', (next) => {
      if (next === 'background') stream.pause();
      if (next === 'active') stream.resume();
    });
    return () => {
      sub.remove();
      if (timer !== null) clearTimeout(timer);
      stream.dispose();
      streamRef.current = null;
    };
  }, [client, sessionId]);

  const retry = useCallback(() => streamRef.current?.retryNow(), []);
  return { transcript, status, retry };
}
