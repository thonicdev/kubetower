import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '../../api';
import type { Extension, ExtensionHomeFigure } from '../../extension';
import { ShellProvider } from '../../shell/ShellContext';
import { renderWithClient, stubFetch } from '../../testing/harness';
import { ExtrasHome, HOME_STALE_MS } from './ExtrasHome';

/** The extras' home: a figure only where one was read, the worst first, one read at a time. */

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

type Read = (cluster: string) => Promise<ExtensionHomeFigure>;

const extra = (key: string, label: string, read?: Read): Extension => ({ key, nav: { label, path: `x/${key}` }, routes: [], ...(read === undefined ? {} : { home: { read } }) });

function mount(extensions: readonly Extension[], off: readonly { key: string; label: string; enabled: boolean; unavailable?: { code: string; reason: string } }[] = []): void {
  stubFetch({
    '/api/c/prod/nav': {
      body: { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', deferred: false, items: [...extensions.map((one) => ({ text: one.nav.label, href: `/c/prod/x/${one.key}` })), { text: 'Queue depth', href: '/c/prod/x/custom/queue-depth' }] }] } },
    },
    '/api/c/prod/extensions': { body: { state: 'ok', items: off } },
  });
  const router = createMemoryRouter([{ path: '/c/:cluster/x', element: <ExtrasHome /> }], { initialEntries: ['/c/prod/x'] });
  renderWithClient(
    <ShellProvider extensions={extensions}>
      <RouterProvider router={router} />
    </ShellProvider>,
  );
}

const keys = () => [...document.querySelectorAll('[data-extra-home]')].map((e) => e.getAttribute('data-extra-home'));
const tile = (key: string) => document.querySelector<HTMLElement>(`[data-extra-home="${key}"]`) as HTMLElement;

describe("the extras' home", () => {
  it('draws what each extra read, the worst first, and no figure where there is none', async () => {
    mount([
      extra('redis', 'Redis viewer'),
      extra('events', 'Event Intelligence', () => Promise.resolve({ level: 'warn', figure: '502', label: 'warnings, 1 h' })),
      extra('kafka', 'Kafka Explorer', () => Promise.resolve({ level: 'bad', figure: '1', label: 'not ready' })),
    ]);
    await waitFor(() => expect(keys()).toEqual(['kafka', 'events', 'redis', '/c/prod/x/custom/queue-depth']));
    expect(tile('kafka').textContent).toBe('Kafka Explorer1not ready');
    expect(tile('redis').textContent).toBe('Redis viewer');
    expect(tile('redis').querySelector('[data-figure]')).toBeNull();
    expect(within(tile('/c/prod/x/custom/queue-depth')).getByRole('link').getAttribute('href')).toBe('/c/prod/x/custom/queue-depth');
  });

  it('reads one extra at a time', async () => {
    let let1: (f: ExtensionHomeFigure) => void = () => {};
    const first = vi.fn<Read>(() => new Promise((resolve) => (let1 = resolve)));
    const second = vi.fn<Read>(() => Promise.resolve({ level: 'ok', figure: '3', label: 'healthy' }));
    mount([extra('events', 'Event Intelligence', first), extra('cnpg', 'Postgres (CNPG)', second)]);
    await waitFor(() => expect(first).toHaveBeenCalledTimes(1));
    expect(second).not.toHaveBeenCalled();
    expect(tile('cnpg').querySelector('[data-figure]')?.getAttribute('data-figure')).toBe('reading');
    let1({ level: 'ok', figure: '0', label: 'warnings, 1 h' });
    await waitFor(() => expect(second).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(tile('cnpg').textContent).toContain('3healthy'));
    expect(first).toHaveBeenCalledTimes(1);
  });

  it.each([['answered', false], ['failed', true]])('reads one extra at a time on coming back, those that %s', async (_, fails) => {
    let now = 0;
    let most = 0;
    const read = vi.fn<Read>(async () => {
      most = Math.max(most, ++now);
      await new Promise((resolve) => setTimeout(resolve, 10));
      now--;
      if (fails) throw new Error('timed out');
      return { level: 'ok', figure: '3', label: 'healthy' };
    });
    const extensions = [extra('events', 'Event Intelligence', read), extra('kafka', 'Kafka Explorer', read), extra('cnpg', 'Postgres (CNPG)', read)];
    stubFetch({
      '/api/c/prod/nav': { body: { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', deferred: false, items: extensions.map((one) => ({ text: one.nav.label, href: `/c/prod/x/${one.key}` })) }] } } },
      '/api/c/prod/extensions': { body: { state: 'ok', items: [] } },
    });
    const client = new QueryClient();
    const visit = async (reads: number) => {
      const router = createMemoryRouter([{ path: '/c/:cluster/x', element: <ExtrasHome /> }], { initialEntries: ['/c/prod/x'] });
      const page = render(
        <QueryClientProvider client={client}>
          <ShellProvider extensions={extensions}>
            <RouterProvider router={router} />
          </ShellProvider>
        </QueryClientProvider>,
      );
      await waitFor(() => expect(document.querySelectorAll('[data-figure]')).toHaveLength(3));
      await waitFor(() => expect([read.mock.calls.length, now]).toEqual([reads, 0]));
      await waitFor(() => expect(document.querySelector('[data-figure="reading"]')).toBeNull());
      await new Promise((resolve) => setTimeout(resolve, 40));
      expect(read).toHaveBeenCalledTimes(reads);
      page.unmount();
    };
    await visit(3);
    // Within the five minutes nothing is read, a failure included.
    await visit(3);
    const real = Date.now.bind(Date);
    vi.spyOn(Date, 'now').mockImplementation(() => real() + HOME_STALE_MS + 1000);
    await visit(6);
    expect(most).toBe(1);
  });

  it('says a read that failed, never as a zero, and still reads the next', async () => {
    mount([extra('events', 'Event Intelligence', () => Promise.reject(new Error('You may not list events.'))), extra('cnpg', 'Postgres (CNPG)', () => Promise.resolve({ level: 'ok', figure: '3', label: 'healthy' }))]);
    await waitFor(() => expect(tile('events').textContent).toBe('Event IntelligenceNot read'));
    expect(within(tile('events')).getByRole('link').getAttribute('title')).toBe('You may not list events.');
    await waitFor(() => expect(tile('cnpg').textContent).toContain('3healthy'));
  });

  it("says a refusal as one where the extra rejects with an error of its own", async () => {
    mount([extra('kafka', 'Kafka Explorer', () => Promise.reject(Object.assign(new Error('You may not list Kafkas here.'), { status: 403, code: 'list_forbidden' })))]);
    await waitFor(() => expect(tile('kafka').textContent).toBe('Kafka ExplorerRefused'));
  });

  it('says no refusal where the 403 is a proxy, or the request itself was turned down', async () => {
    mount([
      extra('events', 'Event Intelligence', () => Promise.reject(new ApiError(403, 'expected JSON'))),
      extra('kafka', 'Kafka Explorer', () => Promise.reject(new ApiError(403, 'Not from this page.', { code: 'origin_rejected' }))),
    ]);
    await waitFor(() => expect(tile('events').textContent).toBe('Event IntelligenceNot read'));
    await waitFor(() => expect(tile('kafka').textContent).toBe('Kafka ExplorerNot read'));
  });

  it('says a refusal as one, never as a failure', async () => {
    mount([extra('events', 'Event Intelligence', () => Promise.reject(new ApiError(403, 'The cluster says you may not list events here.', { code: 'list_forbidden' })))]);
    await waitFor(() => expect(tile('events').textContent).toBe('Event IntelligenceRefused'));
    expect(tile('events').dataset['level']).toBe('unknown');
  });

  it('gives the page a mark for what is wrong or unknown, and none that says all is well', async () => {
    const title = () => screen.getByRole('heading', { name: /Extras/ });
    mount([extra('cnpg', 'Postgres (CNPG)', () => Promise.resolve({ level: 'ok', figure: '3', label: 'healthy' })), extra('redis', 'Redis viewer')]);
    await waitFor(() => expect(tile('cnpg').textContent).toContain('3healthy'));
    expect(title().querySelector('svg')).toBeNull();
    cleanup();
    mount([extra('cnpg', 'Postgres (CNPG)', () => Promise.resolve({ level: 'unknown', figure: '≥ 3', label: 'healthy', partial: true }))]);
    await waitFor(() => expect(tile('cnpg').textContent).toBe('Postgres (CNPG)≥ 3healthyPartly read'));
    expect(tile('cnpg').dataset['level']).toBe('unknown');
    expect(title().querySelector('svg')).not.toBeNull();
  });

  it('says only that it was partly read where nothing may be counted', async () => {
    mount([extra('events', 'Event Intelligence', () => Promise.resolve({ level: 'unknown', partial: true }))]);
    await waitFor(() => expect(tile('events').textContent).toBe('Event IntelligencePartly read'));
    expect(tile('events').dataset['level']).toBe('unknown');
  });

  it('names the only namespace a figure speaks of', async () => {
    mount([extra('cnpg', 'Postgres (CNPG)', () => Promise.resolve({ level: 'ok', figure: '3', label: 'healthy', within: 'shop' }))]);
    await waitFor(() => expect(tile('cnpg').textContent).toBe('Postgres (CNPG)3healthyshop'));
  });

  it('draws no mark on a figure that is calm', async () => {
    mount([extra('events', 'Event Intelligence', () => Promise.resolve({ level: 'off', figure: '0', label: 'warnings, 1 h' }))]);
    await waitFor(() => expect(tile('events').textContent).toBe('Event Intelligence0warnings, 1 h'));
    expect(tile('events').dataset['level']).toBe('off');
    expect(tile('events').querySelector('[role="img"]')).toBeNull();
  });

  it('keeps a figure whose refresh failed, and says how old it is', async () => {
    const read = vi.fn<Read>().mockResolvedValueOnce({ level: 'ok', figure: '3', label: 'healthy' }).mockRejectedValue(new Error('timed out'));
    mount([extra('cnpg', 'Postgres (CNPG)', read)]);
    await waitFor(() => expect(tile('cnpg').textContent).toContain('3healthy'));
    fireEvent.click(await screen.findByRole('button', { name: 'Read again' }));
    await waitFor(() => expect(tile('cnpg').textContent).toMatch(/3healthyOld: read at \d\d:\d\d/));
    // It no longer says that all is well.
    expect(tile('cnpg').dataset['level']).toBe('unknown');
  });

  it('lists what is off or cannot open, each on its switch', async () => {
    mount([extra('redis', 'Redis viewer')], [
      { key: 'redis', label: 'Redis viewer', enabled: true },
      { key: 'dns', label: 'DNS', enabled: false },
      { key: 'argocd', label: 'Delivery Center', enabled: true, unavailable: { code: 'not_served', reason: 'applications.argoproj.io' } },
    ]);
    await waitFor(() => expect([...document.querySelectorAll('[data-extra-off]')].map((e) => e.textContent)).toEqual(['Delivery CenterUnavailable', 'DNSOff']));
    expect(document.querySelector('[data-extra-off="dns"] a')?.getAttribute('href')).toBe('/settings/extra?cluster=prod&extra=dns');
  });
});
