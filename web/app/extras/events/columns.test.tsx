import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createQueryClient } from '../../../ui/src/query/client';
import { ResourceList } from '../../../ui/src/pages/resources/ResourceList';
import { setExtraColumnShown } from '../../../ui/src/pages/resources/extraColumnMemory';
import { ShellProvider } from '../../../ui/src/shell/ShellContext';
import { cellsFrom, hintOf } from './columns';
import type { Change, ColumnAnswer } from './data';
import { events } from './extension';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setExtraColumnShown('events', 'warnings', false);
});

const NOW = '2026-11-15T12:00:00Z';

const rollout: Change = {
  id: 'rollout/shop/web/7',
  kind: 'rollout',
  objectKind: 'Deployment',
  namespace: 'shop',
  name: 'web',
  time: '2026-11-15T11:40:00Z',
  revision: 7,
  imagesBefore: ['app:2.13.0'],
  imagesAfter: ['app:2.14.0'],
  referenced: false,
};

const SECTION = { state: 'read', complete: true } as const;

function answer(kind: string, objects: ColumnAnswer['objects']): ColumnAnswer {
  return {
    kind,
    generatedAt: NOW,
    objects,
    sources: { events: SECTION, replicasets: SECTION, controllerrevisions: SECTION, pods: SECTION, configmaps: SECTION, nodes: SECTION },
    truncated: false,
    complete: true,
  };
}

const PODS_ANSWER = answer('pods', {
  'shop/web-7f9c8d6b5-abcde': { warnings: 4, lastChange: rollout, lastChangeAgeSeconds: 1200 },
  'shop/quiet-1': { state: 'read', warnings: 0, lastChange: null, lastChangeAgeSeconds: null },
  // Events not readable in its namespace, and Warnings cut by the read's cap.
  'shop/batch-1': { state: 'unreadable', warnings: 0, lastChange: null, lastChangeAgeSeconds: null },
  'shop/batch-2': { state: 'partial', warnings: 0, lastChange: rollout, lastChangeAgeSeconds: 1200 },
  'shop/batch-3': { state: 'partial', warnings: 5, lastChange: null, lastChangeAgeSeconds: null },
});

const DEPLOYMENTS_ANSWER = answer('deployments', {
  'shop/web': { warnings: 7, lastChange: rollout, lastChangeAgeSeconds: 1200 },
  'shop/api': { warnings: 0, lastChange: null, lastChangeAgeSeconds: null },
});

function row(name: string, namespace: string) {
  return { id: `${namespace}/${name}`, name, namespace, cells: { name: { text: name }, namespace: { text: namespace } } };
}

const column = (key: string, label: string, order: number, role: string) => ({
  key,
  label,
  visible: true,
  order,
  sortable: true,
  secondary: false,
  gauged: false,
  copyable: false,
  prose: false,
  filterable: false,
  role,
});

function list(kind: string, label: string, names: readonly string[]) {
  return {
    state: 'ok',
    data: {
      kind,
      label,
      namespaced: true,
      columns: [column('name', 'Name', 0, 'name'), column('namespace', 'Namespace', 1, 'namespace')],
      rows: names.map((name) => row(name, 'shop')),
    },
  };
}

// Forty rows on the Pods list: one read for all of them, never one each.
const POD_NAMES = ['web-7f9c8d6b5-abcde', 'quiet-1', ...Array.from({ length: 38 }, (_, i) => `batch-${String(i)}`)];

function menu(on: boolean) {
  const items = on ? [{ text: 'Event Intelligence', href: '/c/lab/x/events' }] : [];
  return { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', items, deferred: false }] } };
}

const COLUMN = '/x/lab/events/column';

function stub(on: boolean) {
  const replies: Record<string, unknown> = {
    '/api/c/lab/r/pods': list('pods', 'Pods', POD_NAMES),
    '/api/c/lab/r/deployments': list('deployments', 'Deployments', ['web', 'api']),
    '/api/c/lab/nav': menu(on),
    '/api/preferences': { rail: { barCount: 1, bars: [], hidden: [], tiles: {} }, columns: { kinds: {} } },
    '/api/c/lab/namespaces': { state: 'ok', items: [{ name: 'shop' }] },
  };
  const fetch = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
    const [path = url, query = ''] = url.split('?');
    let body: unknown = replies[path];
    if (path === COLUMN) {
      const kind = new URLSearchParams(query).get('kind');
      body = kind === 'pods' ? PODS_ANSWER : kind === 'deployments' ? DEPLOYMENTS_ANSWER : undefined;
    }
    if (body === undefined) {
      return Promise.resolve(new Response(JSON.stringify({ code: 'not_found', message: path }), { status: 404, headers: { 'Content-Type': 'application/json' } }));
    }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

const columnCalls = (fetch: ReturnType<typeof stub>) => fetch.mock.calls.filter(([u]) => String(u).startsWith(COLUMN));

function mountList(kind = 'pods') {
  const router = createMemoryRouter([{ path: '/c/:cluster/:kind', element: <ResourceList /> }], { initialEntries: [`/c/lab/${kind}`] });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ShellProvider extensions={[events]}>
        <RouterProvider router={router} />
      </ShellProvider>
    </QueryClientProvider>,
  );
}

const tick = () => {
  setExtraColumnShown('events', 'warnings', true);
};

/** The cell a row draws under a heading. */
function cellOf(rowName: string, heading: string): HTMLElement {
  const table = screen.getByRole('table');
  const headers = within(table).getAllByRole('columnheader');
  const at = headers.findIndex((h) => (h.textContent ?? '').includes(heading));
  const tr = within(table).getByText(rowName).closest('tr');
  const cell = at < 0 || tr === null ? undefined : tr.querySelectorAll<HTMLElement>('td, th')[at];
  if (cell === undefined) throw new Error(`no ${heading} or no ${rowName}`);
  return cell;
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

describe("the lists' Events column", () => {
  it('draws each pod’s Warnings, the latest change on hover, from one read for the list', async () => {
    tick();
    const fetch = stub(true);
    mountList();
    expect(await screen.findByRole('columnheader', { name: /^Events/ })).toBeTruthy();
    await waitFor(() => {
      expect(cellOf('web-7f9c8d6b5-abcde', 'Events').textContent).toBe('4');
    });
    const some = cellOf('web-7f9c8d6b5-abcde', 'Events').querySelector('[title]');
    expect(some?.getAttribute('title')).toBe('4 Warnings, 1 h · rollout web rev. 7, 20 min ago');
    const none = cellOf('quiet-1', 'Events');
    expect(none.textContent).toBe('0');
    expect(none.querySelector('[title]')?.getAttribute('title')).toBe('0 Warnings, 1 h');
    // A row the answer does not name is an empty cell.
    expect(cellOf('batch-0', 'Events').textContent).toBe('');
    // A row whose Events were not read in full is never a 0.
    const unread = cellOf('batch-1', 'Events');
    expect(unread.textContent).toBe('?');
    expect(unread.querySelector('[title]')?.getAttribute('title')).toBe('Events not readable here');
    expect(cellOf('batch-2', 'Events').textContent).toBe('0+');
    expect(cellOf('batch-3', 'Events').textContent).toBe('5+');

    await settle();
    expect(columnCalls(fetch)).toHaveLength(1);
    expect(String(columnCalls(fetch)[0]?.[0])).toBe('/x/lab/events/column?kind=pods');
  });

  it('reads once for the Deployments list, by its own kind', async () => {
    tick();
    const fetch = stub(true);
    mountList('deployments');
    await waitFor(() => {
      expect(cellOf('web', 'Events').textContent).toBe('7');
    });
    expect(cellOf('api', 'Events').textContent).toBe('0');
    await settle();
    expect(columnCalls(fetch).map(([u]) => String(u))).toEqual(['/x/lab/events/column?kind=deployments']);
  });

  it('draws no column and reads nothing while the extra is off', async () => {
    tick();
    const off = stub(false);
    mountList();
    await screen.findByText('web-7f9c8d6b5-abcde');
    await settle();
    expect(screen.queryByRole('columnheader', { name: /^Events/ })).toBeNull();
    expect(columnCalls(off)).toHaveLength(0);

    // The same list with the extra on draws it: the absence above is the switch's.
    cleanup();
    stub(true);
    mountList();
    expect(await screen.findByRole('columnheader', { name: /^Events/ })).toBeTruthy();
  });

  it('is hidden, and reads nothing, until ticked', async () => {
    const fetch = stub(true);
    mountList();
    await screen.findByText('web-7f9c8d6b5-abcde');
    await settle();
    expect(screen.queryByRole('columnheader', { name: /^Events/ })).toBeNull();
    expect(columnCalls(fetch)).toHaveLength(0);
  });

  it('reads nothing until the list is open', async () => {
    tick();
    const fetch = stub(true);
    render(
      <QueryClientProvider client={createQueryClient()}>
        <ShellProvider extensions={[events]}>
          <p>elsewhere</p>
        </ShellProvider>
      </QueryClientProvider>,
    );
    await settle();
    expect(columnCalls(fetch)).toHaveLength(0);

    cleanup();
    mountList();
    await screen.findByRole('columnheader', { name: /^Events/ });
    await settle();
    expect(columnCalls(fetch)).toHaveLength(1);
  });

  it('grades a row with Warnings amber and leaves a quiet one neutral', () => {
    const cells = cellsFrom(PODS_ANSWER);
    expect(cells['shop/web-7f9c8d6b5-abcde']).toEqual({ text: '4', tone: 'warn', hint: '4 Warnings, 1 h · rollout web rev. 7, 20 min ago' });
    expect(cells['shop/quiet-1']).toEqual({ text: '0', hint: '0 Warnings, 1 h' });
  });

  it('never draws a 0 where the Events were not read in full', () => {
    const cells = cellsFrom(PODS_ANSWER);
    expect(cells['shop/batch-1']).toEqual({ text: '?', hint: 'Events not readable here' });
    expect(cells['shop/batch-2']).toEqual({ text: '0+', hint: '0+ Warnings, 1 h, read cut short · rollout web rev. 7, 20 min ago' });
    expect(cells['shop/batch-3']).toEqual({ text: '5+', tone: 'warn', hint: '5+ Warnings, 1 h, read cut short' });
    const zeros = Object.entries(cells).filter(([, c]) => c.text === '0').map(([k]) => k);
    expect(zeros).toEqual(['shop/quiet-1']);
  });

  it('says when the changes were not all read', () => {
    expect(hintOf({ warnings: 2, lastChange: rollout, lastChangeAgeSeconds: 1200, changesPartial: true }, NOW)).toBe(
      '2 Warnings, 1 h · rollout web rev. 7, 20 min ago, not all read',
    );
    expect(hintOf({ warnings: 0, lastChange: null, lastChangeAgeSeconds: null, changesPartial: true }, NOW)).toBe('0 Warnings, 1 h · changes, not all read');
  });

  it('says since when its Warnings repeat when one began before the hour', () => {
    expect(hintOf({ warnings: 43, firstSeenAgeSeconds: 5400, lastChange: null, lastChangeAgeSeconds: null }, NOW)).toBe('43 Warnings, since first seen 1 h ago');
    expect(hintOf({ state: 'partial', warnings: 43, firstSeenAgeSeconds: 9000, lastChange: rollout, lastChangeAgeSeconds: 1200 }, NOW)).toBe(
      '43+ Warnings, since first seen 2 h ago, read cut short · rollout web rev. 7, 20 min ago',
    );
  });

  it('says one Warning, and a change of this minute', () => {
    expect(hintOf({ warnings: 1, lastChange: { ...rollout, time: NOW }, lastChangeAgeSeconds: 0 }, NOW)).toBe('1 Warning, 1 h · rollout web rev. 7, just now');
  });
});
