// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

export interface SseEvent {
  event: string;
  data: string;
}

/**
 * Incremental parser for text/event-stream. Feed it decoded text in whatever
 * pieces the network delivers; it returns the events completed by each piece.
 * Fields the gateway does not use (id, retry) are ignored.
 */
export class SseParser {
  private buffer = '';
  private event = '';
  private data: string[] = [];
  private started = false;

  feed(chunk: string): SseEvent[] {
    if (!this.started && chunk.length > 0) {
      this.started = true;
      if (chunk.charCodeAt(0) === 0xfeff) chunk = chunk.slice(1);
    }
    this.buffer += chunk;

    const out: SseEvent[] = [];
    let start = 0;
    for (;;) {
      const end = this.lineEnd(start);
      if (end === null) break;
      this.line(this.buffer.slice(start, end.at), out);
      start = end.next;
    }
    this.buffer = this.buffer.slice(start);
    return out;
  }

  private lineEnd(from: number): { at: number; next: number } | null {
    for (let i = from; i < this.buffer.length; i++) {
      const c = this.buffer[i];
      if (c === '\n') return { at: i, next: i + 1 };
      if (c === '\r') {
        // A CR at the very end may be half of a CRLF split across chunks.
        // Holding it back delays the event only until the next byte.
        if (i + 1 === this.buffer.length) return null;
        return { at: i, next: this.buffer[i + 1] === '\n' ? i + 2 : i + 1 };
      }
    }
    return null;
  }

  private line(line: string, out: SseEvent[]): void {
    if (line === '') {
      if (this.data.length > 0) {
        out.push({ event: this.event || 'message', data: this.data.join('\n') });
      }
      this.event = '';
      this.data = [];
      return;
    }
    if (line.startsWith(':')) return;

    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') this.event = value;
    else if (field === 'data') this.data.push(value);
  }
}
