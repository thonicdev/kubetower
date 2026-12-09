/**
 * The two live channels a console scene may open, answered from a fixture:
 * a terminal's WebSocket and a log's EventSource.
 *
 * `main.tsx`'s limit 2 says the harness has no websocket; this is the one
 * exception, and it is narrow. A scene that names a transcript gets a socket
 * that opens, prints that transcript as the server's `data` frames
 * (`api/websocket.md`) and then stays open, printing nothing more: the pane
 * draws a session that has already run, which is what a screenshot of one is.
 * Keystrokes and sizes sent to it go nowhere. A channel the scene names no
 * transcript for is refused with the server's own `state` frame, so a pane
 * asking for more than the fixture holds draws a failure rather than an empty
 * terminal.
 *
 * A log follow gets the lines given, each a `line` event, and then nothing:
 * a follow still running, with no `end`. A log the scene names no lines for
 * gets a `state` event saying so, for the same reason.
 *
 * Both are installed before the console mounts and only for the scenes that
 * ask, so every other scene keeps the browser's own, which has nothing to
 * connect to.
 */

/** What a terminal channel prints, by channel (`terminal`, `exec`, …). */
export type Transcripts = Readonly<Partial<Record<string, string>>>;

/** One log line: when, and what the container printed. */
export interface LogLine {
  readonly at: string;
  readonly text: string;
}

/**
 * Notes a request the fixture had no answer for, where the screenshot script
 * and the site spec read it back (`window.__fixtureMisses`): a page drawn from
 * a refusal is not the page the picture is for.
 */
export function recordMiss(what: string): void {
  const page = window as { __fixtureMisses?: string[] };
  (page.__fixtureMisses ??= []).push(what);
}

function base64(text: string): string {
  let binary = '';
  for (const byte of new TextEncoder().encode(text)) binary += String.fromCharCode(byte);
  return btoa(binary);
}

/** The channel a socket address names: `/api/c/<cluster>/ws/<channel>` or `/api/ws/assistant`. */
function channelOf(url: string): string {
  return /\/ws\/([a-z]+)/.exec(new URL(url, window.location.href).pathname)?.[1] ?? '';
}

export function answerTerminals(transcripts: Transcripts): void {
  class FixtureSocket extends EventTarget {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSING = 2;
    static readonly CLOSED = 3;
    readonly url: string;
    readyState = 0;
    binaryType = 'blob';
    onopen: ((event: Event) => void) | null = null;
    onmessage: ((event: MessageEvent<string>) => void) | null = null;
    onclose: ((event: Event) => void) | null = null;
    onerror: ((event: Event) => void) | null = null;

    constructor(url: string | URL) {
      super();
      this.url = String(url);
      const transcript = transcripts[channelOf(this.url)];
      if (transcript === undefined) recordMiss(`WS ${new URL(this.url).pathname}`);
      setTimeout(() => {
        if (this.readyState !== 0) return;
        this.readyState = 1;
        this.onopen?.(new Event('open'));
        const frame =
          transcript === undefined
            ? { type: 'state', state: 'absent', reason: { code: 'unclassified', message: `no fixture for ${new URL(this.url).pathname}` } }
            : { type: 'data', stream: 'stdout', data: base64(transcript) };
        this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(frame) }));
      }, 0);
    }

    send(): void {}

    close(): void {
      if (this.readyState === 3) return;
      this.readyState = 3;
      this.onclose?.(new Event('close'));
    }
  }
  window.WebSocket = FixtureSocket as unknown as typeof WebSocket;
}

export function answerLogs(lines: readonly LogLine[], container: string): void {
  class FixtureSource extends EventTarget {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSED = 2;
    readonly url: string;
    readonly withCredentials = false;
    readyState = 0;
    onopen: ((event: Event) => void) | null = null;
    onmessage: ((event: MessageEvent<string>) => void) | null = null;
    onerror: ((event: Event) => void) | null = null;

    constructor(url: string | URL) {
      super();
      this.url = String(url);
      if (lines.length === 0) recordMiss(`SSE ${this.url}`);
      setTimeout(() => {
        if (this.readyState === 2) return;
        this.readyState = 1;
        this.onopen?.(new Event('open'));
        const events =
          lines.length === 0
            ? [{ type: 'state', state: 'absent', reason: { code: 'unclassified', message: `no fixture for ${this.url}` } }]
            : lines.map((line) => ({ type: 'line', at: line.at, container, text: line.text }));
        for (const event of events) {
          if (this.readyState === 2) return;
          this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(event) }));
        }
      }, 0);
    }

    close(): void {
      this.readyState = 2;
    }
  }
  window.EventSource = FixtureSource as unknown as typeof EventSource;
}
