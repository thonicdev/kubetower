import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { FlightRecordingSection } from './FlightRecording';
import { HeapDumpSection } from './HeapDump';
import { HistogramSection } from './Histogram';
import { pauseText } from './Pause';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const BASE = '/x/kind/runtime/pod/shop/billing-0/app';
const SAID = 'No attach socket is open in this JVM: opening one sends it SIGQUIT once, which it absorbs.';
const JSON_TYPE = { 'Content-Type': 'application/json' };

/** Answers confirm_signal until the request carries the word, then `done`. */
function stub(done: () => Response): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      if ((init?.method ?? 'GET') !== 'POST') return Promise.resolve(new Response('no stub', { status: 599 }));
      asked.push(url);
      if (url.includes('signal=confirm')) return Promise.resolve(done());
      return Promise.resolve(new Response(JSON.stringify({ code: 'confirm_signal', message: SAID }), { status: 409, headers: JSON_TYPE }));
    }),
  );
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:x'), revokeObjectURL: vi.fn() }));
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
  return asked;
}

function file(name: string, pause?: string): Response {
  const headers: Record<string, string> = { 'Content-Type': 'application/octet-stream', 'Content-Disposition': `attachment; filename="${name}"` };
  if (pause !== undefined) headers['X-Pause-Seconds'] = pause;
  return new Response(new Uint8Array(1024), { headers });
}

const props = { cluster: 'kind', namespace: 'shop', name: 'billing-0', container: 'app', failureTitle: {}, noJdk: false, onNoJcmd: () => undefined };

function click(selector: string): void {
  const el = document.querySelector(selector);
  if (!(el instanceof HTMLElement)) throw new Error(`no ${selector}`);
  fireEvent.click(el);
}

async function signalThenSend(asked: string[], first: string): Promise<void> {
  const send = await screen.findByRole('button', { name: 'Send SIGQUIT' });
  expect(send.getAttribute('title')).toBe(SAID);
  expect(asked).toEqual([first]);
}

describe('the attach signal, on the actions that confirm first', () => {
  it('the heap dump sends nothing more until Send SIGQUIT, then says its pause', async () => {
    const asked = stub(() => file('billing-0-app-1.hprof', '0.250000'));
    render(<HeapDumpSection {...props} />);
    click('[data-jvm-heap-dump]');
    click('[data-jvm-heap-go]');
    await signalThenSend(asked, `${BASE}/heapdump?confirm=confirm`);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(document.querySelector('[data-jvm-signal-confirm]')).toBeNull();
    expect(asked).toHaveLength(1);

    click('[data-jvm-heap-dump]');
    click('[data-jvm-heap-go]');
    fireEvent.click(await screen.findByRole('button', { name: 'Send SIGQUIT' }));
    await waitFor(() => {
      expect(document.querySelector('[data-jvm-heap-done]')).not.toBeNull();
    });
    expect(asked.at(-1)).toBe(`${BASE}/heapdump?confirm=confirm&signal=confirm`);
    expect(asked).toHaveLength(3);
    expect(document.querySelector('[data-jvm-pause]')?.textContent).toBe('paused 250 ms');
  });

  it('the class histogram sends nothing more until Send SIGQUIT, then says its pause', async () => {
    const answer = { cluster: 'kind', namespace: 'shop', pod: 'billing-0', container: 'app', state: 'histogram', pid: 1, classes: 1, instances: 1, bytes: 16, rows: [{ rank: 1, instances: 1, bytes: 16, name: 'java.lang.String' }], pauseSeconds: 1.5 };
    const asked = stub(() => new Response(JSON.stringify(answer), { headers: JSON_TYPE }));
    render(<HistogramSection {...props} />);
    click('[data-jvm-histogram-start]');
    click('[data-jvm-histogram-run]');
    await signalThenSend(asked, `${BASE}/histogram`);
    fireEvent.click(screen.getByRole('button', { name: 'Send SIGQUIT' }));
    await waitFor(() => {
      expect(document.querySelector('[data-jvm-histogram-result]')).not.toBeNull();
    });
    expect(asked).toEqual([`${BASE}/histogram`, `${BASE}/histogram?signal=confirm`]);
    expect(document.querySelector('[data-jvm-pause]')?.textContent).toBe('paused 1.50 s');
  });

  it('the flight recording sends nothing more until Send SIGQUIT', async () => {
    const asked = stub(() => file('billing-0-app-1.jfr'));
    render(<FlightRecordingSection {...props} />);
    click('[data-jvm-jfr-record]');
    click('[data-jvm-jfr-go]');
    await signalThenSend(asked, asked[0] ?? '');
    expect(asked[0]).toMatch(/\/recording\?/);
    expect(asked[0]).not.toMatch(/signal=/);
    fireEvent.click(screen.getByRole('button', { name: 'Send SIGQUIT' }));
    await waitFor(() => {
      expect(asked).toHaveLength(2);
    });
    expect(asked[1]).toMatch(/signal=confirm/);
  });
});

describe('the pause', () => {
  it('reads in milliseconds below a second', () => {
    expect([0.0004, 0.012, 0.999, 1.5, 12.34].map(pauseText)).toEqual(['<1 ms', '12 ms', '999 ms', '1.50 s', '12.3 s']);
  });
});
