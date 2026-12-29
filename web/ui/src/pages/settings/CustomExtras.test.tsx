import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { createQueryClient } from '../../query/client';
import { renderInRouter } from '../../testing/harness';
import { customExtrasKey, type CustomExtra, type CustomViewDecl } from '../custom/data';
import { CustomExtras } from './CustomExtras';

/**
 * Settings › Extra › Custom: one card per custom extra, the state and the
 * buttons it allows, each act one request, the list read again after it.
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const SUM = 'ab'.repeat(32);
const NEXT = 'cd'.repeat(32);

const MANIFEST = {
  queries: [{ id: 'up', query: 'sum by (job) (up)', range: '1h', step: '1m' }],
  kinds: [{ id: 'cms', version: 'v1', resource: 'configmaps' }],
  views: [{ id: 'jobs', title: 'Jobs up', widget: 'timeseries' as const, source: 'up' }],
};

function extra(state: CustomExtra['state'], more: Partial<CustomExtra> = {}): CustomExtra {
  return { id: 'up-board', name: 'Up board', version: '1.0.0', origin: 'claude', sha256: SUM, state, manifest: MANIFEST, ...more };
}

interface Sent {
  method: string;
  path: string;
  body: unknown;
}

/** The list at `items`, and every write recorded; each write answers `answer`
 *  and the list then reads `after`. */
function serve(items: CustomExtra[] | 'absent', after?: CustomExtra[], fail?: { status: number; detail: string }): Sent[] {
  const sent: Sent[] = [];
  let now = items;
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(
        new Response(status === 204 ? null : JSON.stringify(body), {
          status,
          headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' },
        }),
      );
    const method = init?.method ?? 'GET';
    if (method !== 'GET') {
      sent.push({ method, path, body: init?.body === undefined ? undefined : JSON.parse(String(init.body)) });
      if (fail !== undefined) return json(fail.status, { status: fail.status, title: 'refused', code: 'invalid', detail: fail.detail });
      if (after !== undefined) now = after;
      if (method === 'DELETE') return json(204, null);
      return json(200, (after ?? [])[0] ?? extra('active'));
    }
    if (path === '/api/extras/custom') {
      return now === 'absent'
        ? json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: 'no route' })
        : json(200, { items: now });
    }
    return json(404, { status: 404, title: 'Not Found', code: 'not_found', detail: path });
  });
  return sent;
}

function card(): HTMLElement {
  const found = document.querySelector<HTMLElement>('[data-custom-extra="up-board"]');
  if (found === null) throw new Error('no card');
  return found;
}

function button(within: ParentNode, attr: string): HTMLButtonElement {
  const found = within.querySelector<HTMLButtonElement>(`[${attr}]`);
  if (found === null) throw new Error(`no ${attr}`);
  return found;
}

async function mounted(): Promise<void> {
  renderInRouter(<CustomExtras cluster="prod" />);
  await waitFor(() => expect(document.querySelector('[data-custom-extras]')).not.toBeNull());
}

describe('the custom extras section', () => {
  it('draws nothing where the console offers no custom extras', async () => {
    serve('absent');
    renderInRouter(<CustomExtras cluster="prod" />);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(document.querySelector('[data-custom-extras]')).toBeNull();
  });

  it('draws an empty section with its two ways in', async () => {
    serve([]);
    await mounted();
    expect(document.querySelector('[data-custom-count]')?.textContent).toBe('0/0 active');
    expect(document.querySelector('[data-custom-from-file]')).not.toBeNull();
    expect(document.querySelector('[data-custom-skill]')?.getAttribute('href')).toBe('/api/extras/custom/skill');
    expect(screen.getByRole('button', { name: /New extra with Claude/ })).not.toBeNull();
    expect(document.querySelector('[data-custom-extra]')).toBeNull();
  });

  it('lights the emblem of an active one only, each drawn from its own id', async () => {
    serve([extra('active'), extra('disabled', { id: 'queue-depth' }), extra('review', { id: 'team-board' })]);
    await mounted();
    await waitFor(() => expect(document.querySelectorAll('[data-custom-extra]')).toHaveLength(3));
    const drawn = [...document.querySelectorAll('[data-custom-extra] [data-emblem]')];
    expect(drawn.map((one) => one.getAttribute('data-emblem'))).toEqual(['on', 'off', 'off']);
    // The two that are off differ by their drawing alone.
    expect(drawn[1]?.innerHTML).not.toBe(drawn[2]?.innerHTML);
  });

  it('draws a list that could not be read as one line, never as an empty section', async () => {
    const detail = "the custom extras' state file cannot be read (/state/custom-extras.json): invalid character";
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 500, title: 'Internal error', code: 'internal', detail }), {
          status: 500,
          headers: { 'Content-Type': 'application/problem+json' },
        }),
      ),
    );
    await mounted();
    await waitFor(() => expect(document.querySelectorAll('[data-extra-failure]')).toHaveLength(1));
    expect(document.querySelector('[data-extra-failure]')?.getAttribute('role')).toBe('alert');
    expect(document.querySelector('[data-extra-failure]')?.textContent).toBe(detail);
    expect(document.querySelector('[data-extra-failure]')?.getAttribute('title')).toBe(detail);
    expect(document.querySelector('[data-extra-failure]')?.className).toContain('truncate');
    expect(document.querySelector('[data-custom-count]')).toBeNull();
    expect(document.querySelector('[data-custom-from-file]')).toBeNull();
    expect(document.querySelector('[data-custom-extra]')).toBeNull();
  });

  it('keeps its list under a badge when reading it again fails, until a read succeeds', async () => {
    serve([extra('active')]);
    const client = createQueryClient();
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={createMemoryRouter([{ path: '*', element: <CustomExtras cluster="prod" /> }], { initialEntries: ['/'] })} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(document.querySelector('[data-custom-extra="up-board"]')).not.toBeNull());
    expect(document.querySelector('[data-custom-stale]')).toBeNull();

    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 500, title: 'Internal Server Error', code: 'unclassified', detail: 'store unreadable' }), {
          status: 500,
          headers: { 'Content-Type': 'application/problem+json' },
        }),
      ),
    );
    await client.refetchQueries({ queryKey: customExtrasKey });
    await waitFor(() => expect(document.querySelector('[data-custom-stale]')).not.toBeNull());
    const stale = document.querySelector('[data-custom-stale]');
    expect(stale?.textContent).toBe('Not refreshed');
    expect(stale?.querySelector('[data-pill="warn"]')?.getAttribute('title')).toBe('store unreadable');
    expect(card().querySelector('[data-custom-state]')?.getAttribute('data-custom-state')).toBe('active');
    expect(document.querySelector('[data-extra-failure]')).toBeNull();

    serve([extra('active')]);
    await client.refetchQueries({ queryKey: customExtrasKey });
    await waitFor(() => expect(document.querySelector('[data-custom-stale]')).toBeNull());
    expect(card()).not.toBeNull();
  });

  it.each([
    ['active', 'active', ['role="switch"', 'data-custom-remove', 'data-custom-open']],
    ['disabled', 'disabled', ['role="switch"', 'data-custom-remove']],
    ['review', 'to review', ['data-custom-review', 'data-custom-remove']],
    ['modified', 'modified', ['data-custom-remove']],
  ] as const)('a card %s says %s and offers only its own buttons', async (state, shown, offered) => {
    serve([extra(state)]);
    await mounted();
    expect(card().querySelector('[data-custom-state]')?.getAttribute('data-custom-state')).toBe(shown);
    expect(card().textContent).toContain('1.0.0');
    const all = ['data-custom-review', 'data-custom-update', 'role="switch"', 'data-custom-remove', 'data-custom-open'];
    for (const attr of all) {
      expect(card().querySelector(`[${attr}]`) !== null, attr).toBe((offered as readonly string[]).includes(attr));
    }
  });

  it('reviews a proposal and installs exactly what was reviewed', async () => {
    const sent = serve([extra('review')], [extra('active')]);
    await mounted();
    fireEvent.click(button(card(), 'data-custom-review'));
    const dialog = document.querySelector<HTMLElement>('[data-custom-review-dialog]');
    expect(dialog?.querySelector('[data-custom-queries]')?.textContent).toContain('sum by (job) (up)');
    expect(dialog?.querySelector('[data-custom-kinds]')?.textContent).toContain('v1 configmaps');
    expect(dialog?.querySelector('[data-custom-views]')?.textContent).toContain('Jobs up');
    fireEvent.click(button(document, 'data-custom-install'));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toEqual({
      method: 'POST',
      path: '/api/extras/custom/up-board/install',
      body: { version: '1.0.0', sha256: SUM },
    });
    await waitFor(() => expect(card().querySelector('[data-custom-state]')?.getAttribute('data-custom-state')).toBe('active'));
    expect(document.querySelector('[data-custom-review-dialog]')).toBeNull();
  });

  it('dates a proposal to review, and only a proposal', async () => {
    const at = new Date(2026, 11, 3, 9, 30).toISOString();
    serve([extra('review', { proposedAt: at })]);
    await mounted();
    fireEvent.click(button(card(), 'data-extra-about'));
    expect(card().className).toContain('border-accent');
    const date = document.querySelector('[data-custom-about] [data-custom-proposed]');
    expect(date?.textContent).toBe('2026-12-03');
    expect(date?.querySelector('[title]')?.getAttribute('title')).toBe(at);

    cleanup();
    vi.unstubAllGlobals();
    serve([extra('active', { proposedAt: at })]);
    await mounted();
    fireEvent.click(button(card(), 'data-extra-about'));
    expect(document.querySelector('[data-custom-about]')).not.toBeNull();
    expect(document.querySelector('[data-custom-proposed]')).toBeNull();
    expect(card().className).not.toContain('border-accent');
  });

  it('shows what a proposal that updates an installed extra adds', async () => {
    serve([
      extra('review', {
        version: '1.1.0',
        updates: '1.0.0',
        diff: {
          addedQueries: [{ id: 'cpu', query: 'sum(rate(container_cpu_usage_seconds_total[5m]))' }],
          removedQueries: [],
          addedKinds: [],
          removedKinds: [{ id: 'cms', version: 'v1', resource: 'configmaps' }],
        },
      }),
    ]);
    await mounted();
    expect(card().querySelector('[data-custom-version-shown]')?.textContent).toBe('→ 1.1.0');
    expect(card().querySelector('[title="up-board 1.0.0 → 1.1.0"]')).not.toBeNull();
    fireEvent.click(button(card(), 'data-custom-review'));
    const rows = [...document.querySelectorAll('[data-custom-diff-row]')].map((row) => row.getAttribute('data-custom-diff-row'));
    expect(rows).toEqual(['added', 'removed']);
    expect(button(document, 'data-custom-install').textContent).toBe('Update');
  });

  const CPU: CustomViewDecl = { id: 'cpu', title: 'CPU', widget: 'value', source: 'up' };
  const NO_DIFF = { addedQueries: [], removedQueries: [], addedKinds: [], removedKinds: [] };

  /** The review of 1.1.0, proposed over the installed 1.0.0. */
  async function reviewed(installed: CustomViewDecl[], proposed: CustomViewDecl[]): Promise<Element[]> {
    serve([
      extra('active', { manifest: { ...MANIFEST, views: installed } }),
      extra('review', { version: '1.1.0', sha256: NEXT, updates: '1.0.0', diff: NO_DIFF, manifest: { ...MANIFEST, views: proposed } }),
    ]);
    await mounted();
    const proposal = document.querySelector<HTMLElement>('[data-custom-version="1.1.0"]');
    if (proposal === null) throw new Error('no proposal');
    fireEvent.click(button(proposal, 'data-custom-review'));
    return [...document.querySelectorAll('[data-custom-review-dialog] [data-custom-view-mark]')];
  }

  it('marks exactly the view an update adds', async () => {
    const marked = await reviewed(MANIFEST.views, [...MANIFEST.views, CPU]);
    expect(marked.map((row) => [row.getAttribute('data-custom-view-row'), row.getAttribute('data-custom-view-mark')])).toEqual([['cpu', 'added']]);
    expect(marked[0]?.querySelector('[data-pill]')?.textContent).toBe('added');
    expect(document.querySelector('[data-custom-diff]')).toBeNull();
  });

  it('marks the view an update removes', async () => {
    const marked = await reviewed([...MANIFEST.views, CPU], MANIFEST.views);
    expect(marked.map((row) => [row.getAttribute('data-custom-view-row'), row.getAttribute('data-custom-view-mark')])).toEqual([['cpu', 'removed']]);
    expect(marked[0]?.textContent).toContain('CPU');
    expect(marked[0]?.querySelector('[data-pill]')?.textContent).toBe('removed');
    expect(document.querySelectorAll('[data-custom-review-dialog] [data-custom-view-row]')).toHaveLength(2);
  });

  it('marks no view when an update keeps the same views', async () => {
    const marked = await reviewed(MANIFEST.views, MANIFEST.views);
    expect(marked).toHaveLength(0);
    expect(document.querySelectorAll('[data-custom-review-dialog] [data-custom-view-row]')).toHaveLength(1);
  });

  it('marks added, changed and removed views together, and leaves a kept view unmarked', async () => {
    const mem: CustomViewDecl = { id: 'mem', title: 'Memory', widget: 'value', source: 'up' };
    const fresh: CustomViewDecl = { id: 'fresh', title: 'Fresh', widget: 'table', source: 'up' };
    const marked = await reviewed([...MANIFEST.views, CPU, mem], [...MANIFEST.views, { ...CPU, widget: 'table' }, fresh]);
    expect(marked.map((row) => [row.getAttribute('data-custom-view-row'), row.getAttribute('data-custom-view-mark')])).toEqual([
      ['cpu', 'changed'],
      ['fresh', 'added'],
      ['mem', 'removed'],
    ]);
    const changed = marked[0]?.querySelector('[data-pill]');
    expect(changed?.textContent).toBe('changed');
    expect(changed?.getAttribute('title')).toBe('widget');
    expect(document.querySelector('[data-custom-view-row="jobs"]')?.hasAttribute('data-custom-view-mark')).toBe(false);
  });

  const CHANGES: [string, Partial<CustomViewDecl>][] = [
    ['title', { title: 'CPU now' }],
    ['source', { source: 'mem' }],
    ['columns', { columns: ['.metadata.name'] }],
    ['labelSelector', { labelSelector: 'app=web' }],
  ];
  it.each(CHANGES)('marks a view whose %s changed', async (field, change) => {
    const marked = await reviewed([CPU], [{ ...CPU, ...change }]);
    expect(marked.map((row) => row.getAttribute('data-custom-view-mark'))).toEqual(['changed']);
    expect(marked[0]?.querySelector('[data-pill]')?.getAttribute('title')).toBe(field);
  });

  it('marks every view added, as Changes lists every query, when the installed file cannot be read', async () => {
    const unread = extra('modified');
    delete unread.manifest;
    serve([
      unread,
      extra('review', {
        version: '1.1.0',
        sha256: NEXT,
        updates: '1.0.0',
        diff: { ...NO_DIFF, addedQueries: MANIFEST.queries, addedKinds: MANIFEST.kinds },
        manifest: { ...MANIFEST, views: [...MANIFEST.views, CPU] },
      }),
    ]);
    await mounted();
    const proposal = document.querySelector<HTMLElement>('[data-custom-version="1.1.0"]');
    if (proposal === null) throw new Error('no proposal');
    fireEvent.click(button(proposal, 'data-custom-review'));
    const marked = [...document.querySelectorAll('[data-custom-review-dialog] [data-custom-view-mark]')];
    expect(marked.map((row) => [row.getAttribute('data-custom-view-row'), row.getAttribute('data-custom-view-mark')])).toEqual([
      ['jobs', 'added'],
      ['cpu', 'added'],
    ]);
    expect(document.querySelectorAll('[data-custom-diff-row="added"]')).toHaveLength(2);
  });

  it('marks no view on a first install', async () => {
    serve([extra('review')]);
    await mounted();
    fireEvent.click(button(card(), 'data-custom-review'));
    expect(document.querySelector('[data-custom-view-row="jobs"]')).not.toBeNull();
    expect(document.querySelector('[data-custom-view-mark]')).toBeNull();
  });

  it('marks the view a held update adds', async () => {
    serve([
      extra('active', {
        update: { version: '2.0.0', sha256: NEXT, state: 'held', diff: NO_DIFF, manifest: { ...MANIFEST, views: [...MANIFEST.views, CPU] } },
      }),
    ]);
    await mounted();
    fireEvent.click(button(card(), 'data-custom-update'));
    const marked = [...document.querySelectorAll('[data-custom-update-dialog] [data-custom-view-mark]')];
    expect(marked.map((row) => [row.getAttribute('data-custom-view-row'), row.getAttribute('data-custom-view-mark')])).toEqual([['cpu', 'added']]);
  });

  it('confirms a held update after showing its difference', async () => {
    const held = extra('active', {
      update: {
        version: '2.0.0',
        sha256: NEXT,
        state: 'held',
        diff: { addedQueries: [{ id: 'mem', query: 'sum(container_memory_working_set_bytes)' }], removedQueries: [], addedKinds: [], removedKinds: [] },
      },
    });
    const sent = serve([held], [extra('active', { version: '2.0.0', sha256: NEXT })]);
    await mounted();
    expect(card().querySelector('[data-custom-held]')?.textContent).toBe('2.0.0 held');
    fireEvent.click(button(card(), 'data-extra-about'));
    expect(document.querySelector('[data-custom-about-held]')?.textContent).toBe('2.0.0 held');
    fireEvent.click(screen.getAllByRole('button', { name: 'Close' }).at(-1) as HTMLElement);
    fireEvent.click(button(card(), 'data-custom-update'));
    expect(document.querySelector('[data-custom-update-dialog] [data-custom-diff]')?.textContent).toContain('container_memory_working_set_bytes');
    fireEvent.click(button(document, 'data-custom-confirm-update'));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.body).toEqual({ version: '2.0.0', sha256: NEXT });
  });

  it('says in About where it came from, its hash and what is wrong with it', async () => {
    serve([extra('modified', { reasons: ['manifest.json: sha256 is not the one pinned'] })]);
    await mounted();
    fireEvent.click(button(card(), 'data-extra-about'));
    const about = document.querySelector<HTMLElement>('[data-custom-about="up-board"]');
    expect(about?.textContent).toContain('up-board · 1.0.0');
    expect(about?.querySelector('[data-custom-origin]')?.textContent).toBe('Claude');
    expect(about?.querySelector(`[title="sha256 ${SUM}"]`)?.textContent).toBe(SUM.slice(0, 12));
    expect(about?.querySelector('[data-custom-reasons]')?.textContent).toBe('manifest.json: sha256 is not the one pinned');
    expect(about?.querySelector('[data-custom-queries]')).not.toBeNull();
    // Not running: no page to open.
    expect(about?.querySelector('[data-custom-about-open]')).toBeNull();
    fireEvent.click(about?.closest('[role="dialog"]')?.querySelector('[data-dialog-cancel]') as HTMLElement);
    // Closed, and nothing opened in its place: not the question that removes it.
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it('opens its page from About, and removes it from there once confirmed', async () => {
    const sent = serve([extra('active')], []);
    await mounted();
    fireEvent.click(button(card(), 'data-extra-about'));
    expect(document.querySelector('[data-custom-about-open]')?.getAttribute('href')).toBe('/c/prod/x/custom/up-board');
    fireEvent.click(button(document, 'data-custom-about-remove'));
    expect(document.querySelector('[data-custom-about]')).toBeNull();
    expect(sent).toHaveLength(0);
    fireEvent.click(button(document, 'data-custom-confirm-remove'));
    await waitFor(() => expect(sent).toHaveLength(1));
  });

  it('turns an extra off and on', async () => {
    const sent = serve([extra('active')], [extra('disabled')]);
    await mounted();
    fireEvent.click(button(card(), 'role="switch"'));
    await waitFor(() => expect(card().querySelector('[data-custom-state]')?.getAttribute('data-custom-state')).toBe('disabled'));
    expect(sent[0]).toEqual({ method: 'PUT', path: '/api/extras/custom/up-board/enabled', body: { enabled: false } });
  });

  it('asks once: a switch whose write is in flight answers no press', async () => {
    serve([extra('active')]);
    await mounted();
    const asked = vi.fn(() => new Promise<Response>(() => undefined));
    vi.stubGlobal('fetch', asked);
    const toggle = button(card(), 'role="switch"');
    fireEvent.click(toggle);
    await waitFor(() => expect(toggle.getAttribute('aria-disabled')).toBe('true'));
    fireEvent.click(toggle);
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(asked).toHaveBeenCalledTimes(1);
  });

  it('removes an extra only once confirmed', async () => {
    const sent = serve([extra('active')], []);
    await mounted();
    fireEvent.click(button(card(), 'data-custom-remove'));
    expect(sent).toHaveLength(0);
    fireEvent.click(button(document, 'data-custom-confirm-remove'));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toEqual({ method: 'DELETE', path: '/api/extras/custom/up-board/1.0.0', body: undefined });
    await waitFor(() => expect(document.querySelector('[data-custom-extra]')).toBeNull());
  });

  it('removes nothing on Cancel', async () => {
    const sent = serve([extra('active')], []);
    await mounted();
    fireEvent.click(button(card(), 'data-custom-remove'));
    fireEvent.click(button(document, 'data-dialog-cancel'));
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(sent).toHaveLength(0);
    expect(card()).not.toBeNull();
  });

  it('sends a file as a proposal and opens its review', async () => {
    const sent = serve([], [extra('review', { origin: 'file' })]);
    await mounted();
    const input = document.querySelector<HTMLInputElement>('[data-custom-file]');
    if (input === null) throw new Error('no file input');
    const file = new File([JSON.stringify({ id: 'up-board', version: '1.0.0' })], 'manifest.json', { type: 'application/json' });
    fireEvent.change(input, { target: { files: [file] } });
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toEqual({ method: 'POST', path: '/api/extras/custom/proposals', body: { id: 'up-board', version: '1.0.0' } });
    await waitFor(() => expect(document.querySelector('[data-custom-review-dialog]')).not.toBeNull());
  });

  it('says in one line that a file is not JSON, and sends nothing', async () => {
    const sent = serve([]);
    await mounted();
    const input = document.querySelector<HTMLInputElement>('[data-custom-file]');
    if (input === null) throw new Error('no file input');
    fireEvent.change(input, { target: { files: [new File(['{nope'], 'manifest.json')] } });
    await waitFor(() => expect(document.querySelector('[data-custom-unread]')?.textContent).toBe('Not a JSON file'));
    expect(sent).toHaveLength(0);
  });

  it('draws a refused write in one line', async () => {
    serve([extra('active')], undefined, { status: 400, detail: 'the manifest is not valid' });
    await mounted();
    fireEvent.click(button(card(), 'role="switch"'));
    await waitFor(() => expect(document.querySelector('[data-extra-failure]')).not.toBeNull());
  });
});
