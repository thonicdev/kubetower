import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { capabilitiesQuery } from '../../api/queries';
import { createQueryClient } from '../../query/client';
import { renderWithClient } from '../../testing/harness';
import { CustomExtraPage, formatValue, seriesLabel, Widget } from './CustomExtraPage';
import { customExtrasKey, type CustomView } from './data';

afterEach(() => {
  vi.unstubAllGlobals();
});

const SUM = 'ab'.repeat(32);

function view(widget: CustomView['widget'], more: Partial<CustomView> = {}): CustomView {
  return {
    id: 'v',
    title: 'V',
    widget,
    series: [
      {
        labels: { job: 'api' },
        points: [
          { t: 0, v: 1, x: 0, y: 0 },
          { t: 60, v: 3, x: 1, y: 1 },
        ],
      },
    ],
    min: 1,
    max: 3,
    start: 0,
    end: 60,
    columns: [],
    rows: [],
    cut: false,
    ...more,
  };
}

describe('a custom view', () => {
  it('draws a time series as the server placed it, y flipped for the screen', () => {
    renderWithClient(<Widget view={view('timeseries')} source="up" />);
    const line = document.querySelector('[data-custom-line="job=api"]');
    expect(line?.getAttribute('points')).toBe('0,1 1,0');
    expect(document.querySelector('[data-custom-max]')?.textContent).toBe('3');
    expect(document.querySelector('[data-custom-min]')?.textContent).toBe('1');
  });

  it('draws a value as its last point', () => {
    renderWithClient(<Widget view={view('value')} source="up" />);
    expect(document.querySelector('[data-custom-value]')?.getAttribute('data-custom-value')).toBe('3');
  });

  it('draws a table one row per series', () => {
    renderWithClient(<Widget view={view('table')} source="up" />);
    expect(document.querySelector('[data-custom-table]')?.textContent).toBe('job=api3');
  });

  it('draws objects with their columns, and marks a cut list', () => {
    renderWithClient(
      <Widget view={view('objects', { series: [], columns: ['Name', 'Namespace'], rows: [['web', 'shop']], cut: true })} source="up" />,
    );
    expect(document.querySelector('[data-custom-objects] thead')?.textContent).toBe('NameNamespace');
    expect(document.querySelector('[data-custom-objects] tbody')?.textContent).toBe('webshop');
    expect(document.querySelector('[data-custom-cut]')).not.toBeNull();
  });

  it('marks an objects list narrowed to nothing as cut, never as No data', () => {
    renderWithClient(<Widget view={view('objects', { series: [], columns: ['Name', 'Namespace'], rows: [], cut: true })} source="up" />);
    expect(document.querySelector('[data-custom-cut]')).not.toBeNull();
    expect(document.querySelector('[data-custom-empty]')).toBeNull();
  });

  it('says No data when nothing came back', () => {
    renderWithClient(<Widget view={view('timeseries', { series: [] })} source="up" />);
    expect(document.querySelector('[data-custom-empty]')?.textContent).toBe('No data');
  });

  it.each(['timeseries', 'value', 'table'] as const)('marks a partial %s, and opens its warnings', (widget) => {
    renderWithClient(<Widget view={view(widget, { warnings: ['store-1 did not answer', 'slow'] })} source="up" />);
    const mark = document.querySelector('[data-custom-partial]');
    expect(mark?.querySelector('summary')?.textContent).toContain('Partial');
    expect(mark?.querySelector('summary')?.getAttribute('title')).toBe('store-1 did not answer\nslow');
    expect([...(mark?.querySelectorAll('li') ?? [])].map((li) => li.textContent)).toEqual(['store-1 did not answer', 'slow']);
    expect(document.querySelector('[data-custom-chart], [data-custom-value], [data-custom-table]')).not.toBeNull();
  });

  it.each(['timeseries', 'value', 'table'] as const)('marks a partial %s of no series, never as No data', (widget) => {
    renderWithClient(<Widget view={view(widget, { series: [], warnings: ['store-1 did not answer'] })} source="up" />);
    expect(document.querySelector('[data-custom-partial]')).not.toBeNull();
    expect(document.querySelector('[data-custom-empty]')).toBeNull();
  });

  it('marks no whole answer', () => {
    renderWithClient(<Widget view={view('value')} source="up" />);
    expect(document.querySelector('[data-custom-partial]')).toBeNull();
  });

  it('names a series with labels key=value, and one without after its source', () => {
    expect(seriesLabel({ labels: { __name__: 'up', job: 'api', instance: 'a' }, points: [] }, 'up')).toBe('job=api, instance=a');
    expect(seriesLabel({ labels: {}, points: [] }, 'cpu')).toBe('cpu');
    expect(seriesLabel({ labels: { __name__: 'up' }, points: [] }, 'cpu')).toBe('up');
  });

  it('draws every series that shares a name, each under its own key', () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const point = [{ t: 0, v: 1, x: 1, y: 1 }];
    const twins = { series: [{ labels: {}, points: point }, { labels: {}, points: point }] };
    renderWithClient(<Widget view={view('table', twins)} source="cpu" />);
    expect(document.querySelectorAll('[data-custom-table] tr')).toHaveLength(2);
    cleanup();
    renderWithClient(<Widget view={view('timeseries', twins)} source="cpu" />);
    expect(document.querySelectorAll('[data-custom-line="cpu"]')).toHaveLength(2);
    expect(document.querySelectorAll('[data-custom-chart] li')).toHaveLength(2);
    cleanup();
    const named = { series: [{ labels: { __name__: 'a' }, points: point }, { labels: { __name__: 'b' }, points: point }] };
    renderWithClient(<Widget view={view('table', named)} source="cpu" />);
    expect(document.querySelector('[data-custom-table]')?.textContent).toBe('a1b1');
    expect(errors.mock.calls.filter((call) => String(call[0]).includes('same key'))).toEqual([]);
    errors.mockRestore();
  });

  it('draws a label-less row and line under the name of their source', () => {
    const bare = { series: [{ labels: {}, points: [{ t: 0, v: 7, x: 1, y: 1 }] }] };
    renderWithClient(<Widget view={view('table', bare)} source="cpu" />);
    expect(document.querySelector('[data-custom-table]')?.textContent).toBe('cpu7');
    cleanup();
    renderWithClient(<Widget view={view('timeseries', bare)} source="cpu" />);
    expect(document.querySelector('[data-custom-line="cpu"]')).not.toBeNull();
    expect(document.querySelector('[data-custom-chart] ul')?.textContent).toBe('cpu');
  });

  it('numbers as a reader expects', () => {
    expect(formatValue(0.123456)).toBe('0.123');
    expect(formatValue(1234.56)).toBe('1234.6');
    expect(formatValue(0)).toBe('0');
    expect(formatValue(2e10)).toBe('2.00e+10');
  });
});

/** The opening each view read named, in order. */
let openings: string[] = [];

/** Capabilities a test answers itself, when it chooses (`serve`'s `later`). */
const SHARED_CAPABILITIES = {
  mode: 'shared',
  localShell: false,
  podExec: true,
  nodeShell: false,
  assistant: false,
  portForward: false,
  preferences: false,
  kindPreferences: false,
  replicated: false,
  readOnly: { writesRefused: false, detailWritesRefused: false, fence: 'off', measured: true },
};

function serve(state: string, viewAnswer: unknown, mode?: 'shared', later?: Promise<unknown>): string[] {
  openings = [];
  const read: string[] = [];
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    read.push(path);
    if (raw.includes('/views/')) openings.push(new URL(raw, 'http://x').searchParams.get('opening') ?? '');
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
    if (path === '/api/capabilities' && later !== undefined) {
      return later.then((body) => json(200, body));
    }
    if (path === '/api/extras/custom' && mode === undefined) {
      return json(200, {
        items: [
          {
            id: 'up-board',
            name: 'Up board',
            version: '1.0.0',
            sha256: SUM,
            state,
            manifest: { queries: [], kinds: [], views: [{ id: 'jobs', title: 'Jobs up', widget: 'value', source: 'up' }] },
          },
        ],
      });
    }
    if (path === '/api/c/prod/extras/custom/up-board/views/jobs') return json(200, viewAnswer);
    return json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: path });
  });
  return read;
}

/** Whether the line saying the extra is absent was drawn, at any moment from now. */
function watchAbsent(): () => boolean {
  let seen = false;
  const observer = new MutationObserver(() => {
    if (document.querySelector('[data-custom-page-absent]') !== null) seen = true;
  });
  observer.observe(document.body, { childList: true, subtree: true, attributes: true });
  return () => {
    observer.disconnect();
    return seen || document.querySelector('[data-custom-page-absent]') !== null;
  };
}

function page(client = createQueryClient()): void {
  const router = createMemoryRouter([{ path: '/c/:cluster/x/custom/:id', element: <CustomExtraPage /> }], {
    initialEntries: ['/c/prod/x/custom/up-board'],
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

describe('a custom extra page', () => {
  it('draws each view of an active extra', async () => {
    serve('active', { state: 'ok', data: view('value') });
    page();
    await waitFor(() => expect(document.querySelector('[data-custom-view="jobs"] [data-custom-value]')).not.toBeNull());
    expect(document.querySelector('[data-custom-page]')?.textContent).toContain('Up board');
  });

  it('names one opening of a view in each of its reads, and another when it is opened again', async () => {
    serve('active', { state: 'ok', data: view('value') });
    page();
    await waitFor(() => expect(openings.length).toBeGreaterThan(0));
    const first = openings[0] ?? '';
    expect(first).toMatch(/^[a-z0-9]{1,32}$/);
    cleanup();
    page();
    await waitFor(() => expect(openings.length).toBeGreaterThan(1));
    expect(openings.at(-1)).toMatch(/^[a-z0-9]{1,32}$/);
    expect(openings.at(-1)).not.toBe(first);
  });

  it('names a label-less series after the source its manifest declares', async () => {
    serve('active', { state: 'ok', data: view('table', { series: [{ labels: {}, points: [{ t: 0, v: 2, x: 1, y: 1 }] }] }) });
    page();
    await waitFor(() => expect(document.querySelector('[data-custom-view="jobs"] [data-custom-table]')?.textContent).toBe('up2'));
  });

  it('says in one line what a view could not draw', async () => {
    serve('active', { state: 'unreadable', reason: { code: 'unclassified', message: 'Prometheus refused the query' } });
    page();
    await waitFor(() =>
      expect(document.querySelector('[data-custom-view-state="unreadable"]')?.textContent).toBe('Prometheus refused the query'),
    );
  });

  it('says in one line that the list could not be read, never that the extra is absent', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 500, title: 'Internal Server Error', code: 'unclassified', detail: 'store unreadable' }), {
          status: 500,
          headers: { 'Content-Type': 'application/problem+json' },
        }),
      ),
    );
    page();
    await waitFor(() => expect(document.querySelector('[data-custom-page-failed]')).not.toBeNull());
    expect(document.querySelector('[data-custom-page-failed]')?.getAttribute('role')).toBe('alert');
    expect(document.querySelector('[data-custom-page-absent]')).toBeNull();
  });

  it('keeps a drawn page when a refetch of the list fails', async () => {
    serve('active', { state: 'ok', data: view('value') });
    const client = createQueryClient();
    page(client);
    await waitFor(() => expect(document.querySelector('[data-custom-view="jobs"] [data-custom-value]')).not.toBeNull());
    expect(document.querySelector('[data-custom-page-stale]')).toBeNull();

    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 500, title: 'Internal Server Error', code: 'unclassified', detail: 'store unreadable' }), {
          status: 500,
          headers: { 'Content-Type': 'application/problem+json' },
        }),
      ),
    );
    await client.refetchQueries({ queryKey: customExtrasKey });
    await waitFor(() => expect(client.getQueryState(customExtrasKey)?.status).toBe('error'));
    expect(document.querySelector('[data-custom-page-failed]')).toBeNull();
    expect(document.querySelector('[data-custom-view="jobs"] [data-custom-value]')).not.toBeNull();
    const stale = document.querySelector('[data-custom-page-stale]');
    expect(stale?.textContent).toBe('Not refreshed');
    expect(stale?.querySelector('[data-pill="warn"]')?.getAttribute('title')).toBe('store unreadable');

    serve('active', { state: 'ok', data: view('value') });
    await client.refetchQueries({ queryKey: customExtrasKey });
    await waitFor(() => expect(document.querySelector('[data-custom-page-stale]')).toBeNull());
  });

  it('says a shared console has no such extra, without asking for the list', async () => {
    const read = serve('active', { state: 'ok', data: view('value') }, 'shared');
    // Known before the page opens, as after any other page of the console.
    const client = createQueryClient();
    client.setQueryData(capabilitiesQuery().queryKey, {
      mode: 'shared',
      localShell: false,
      podExec: true,
      nodeShell: false,
      assistant: false,
      portForward: false,
      preferences: false,
      kindPreferences: false,
      replicated: false,
      readOnly: { writesRefused: false, detailWritesRefused: false, fence: 'off', measured: true },
    });
    page(client);
    await waitFor(() => expect(document.querySelector('[data-custom-page-absent="up-board"]')).not.toBeNull());
    expect(document.body.textContent).not.toContain('Reading');
    expect(read).not.toContain('/api/extras/custom');
  });

  it('opened cold on a shared console, asks for no list while the capabilities are still on their way', async () => {
    let answer: (body: unknown) => void = () => undefined;
    const capabilities = new Promise<unknown>((done) => {
      answer = done;
    });
    const read = serve('active', { state: 'ok', data: view('value') }, 'shared', capabilities);
    page();
    await waitFor(() => expect(read).toContain('/api/capabilities'));
    await new Promise((done) => setTimeout(done, 50));
    expect(read).not.toContain('/api/extras/custom');
    answer(SHARED_CAPABILITIES);
    await waitFor(() => expect(document.querySelector('[data-custom-page-absent="up-board"]')).not.toBeNull());
    expect(read).not.toContain('/api/extras/custom');
  });

  it('opened cold on a desktop console, reads until the capabilities answer, never saying the extra is absent', async () => {
    let answer: (body: unknown) => void = () => undefined;
    const capabilities = new Promise<unknown>((done) => {
      answer = done;
    });
    const read = serve('active', { state: 'ok', data: view('value') }, undefined, capabilities);
    const absent = watchAbsent();
    page();
    await waitFor(() => expect(read).toContain('/api/capabilities'));
    await new Promise((done) => setTimeout(done, 50));
    expect(document.querySelector('[role="status"]')?.textContent).toBe('Reading…');
    answer({ ...SHARED_CAPABILITIES, mode: 'desktop' });
    await waitFor(() => expect(document.querySelector('[data-custom-view="jobs"] [data-custom-value]')).not.toBeNull());
    expect(absent()).toBe(false);
  });

  it('where the capabilities fail, reads the list anyway, never saying the extra is absent', async () => {
    const read = serve('active', { state: 'ok', data: view('value') });
    const served = globalThis.fetch;
    vi.stubGlobal('fetch', (input: RequestInfo | URL) =>
      String(typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url).startsWith('/api/capabilities')
        ? Promise.reject(new TypeError('Failed to fetch'))
        : served(input),
    );
    const absent = watchAbsent();
    page();
    await waitFor(() => expect(document.querySelector('[data-custom-view="jobs"] [data-custom-value]')).not.toBeNull(), {
      timeout: 10_000,
    });
    expect(read).toContain('/api/extras/custom');
    expect(absent()).toBe(false);
  }, 15_000);

  it('draws nothing of an extra that is not active, and asks for no view', async () => {
    const read = serve('disabled', { state: 'ok', data: view('value') });
    page();
    await waitFor(() => expect(document.querySelector('[data-custom-page-absent="up-board"]')).not.toBeNull());
    expect(read.filter((path) => path.includes('/views/'))).toEqual([]);
  });
});
