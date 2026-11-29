import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createQueryClient } from '../../../ui/src/query/client';
import { ResourceList } from '../../../ui/src/pages/resources/ResourceList';
import { setExtraColumnShown } from '../../../ui/src/pages/resources/extraColumnMemory';
import { ShellProvider } from '../../../ui/src/shell/ShellContext';
import { cellsFrom } from './columns';
import { resetSharedStats, type Figures, type Stats } from './data';
import { dns } from './extension';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setExtraColumnShown('dns', 'qps', false);
  setExtraColumnShown('dns', 'servfail', false);
  resetSharedStats();
});

const fig = (over: Partial<Figures> = {}): Figures => ({ qps: 131, nxdomain: 0.08, servfail: 0.064, p50: 0.0005, p99: 0.02, cacheHit: 0.77, ...over });

function stats(over: Partial<Stats> = {}): Stats {
  return {
    state: 'read',
    span: '15m',
    namespace: 'kube-system',
    now: fig(),
    pods: [
      { pod: 'coredns-aaaa-1', figures: fig() },
      { pod: 'coredns-aaaa-2', figures: fig({ qps: 9.25, servfail: 0.002 }) },
      { pod: 'coredns-aaaa-3', figures: null },
    ],
    upstreams: [],
    ...over,
  };
}

function row(id: string, name: string, namespace: string) {
  return { id, name, namespace, cells: { name: { text: name }, namespace: { text: namespace } } };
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

const PODS = {
  state: 'ok',
  data: {
    kind: 'pods',
    label: 'Pods',
    namespaced: true,
    columns: [column('name', 'Name', 0, 'name'), column('namespace', 'Namespace', 1, 'namespace')],
    rows: [
      row('kube-system/coredns-aaaa-1', 'coredns-aaaa-1', 'kube-system'),
      row('kube-system/coredns-aaaa-2', 'coredns-aaaa-2', 'kube-system'),
      row('kube-system/coredns-aaaa-3', 'coredns-aaaa-3', 'kube-system'),
      row('kube-system/kube-proxy-bbbb', 'kube-proxy-bbbb', 'kube-system'),
      row('shop/web-cccc', 'web-cccc', 'shop'),
    ],
  },
};

function menu(on: boolean) {
  const items = on ? [{ text: 'DNS', href: '/c/lab/x/dns' }] : [];
  return { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', items, deferred: false }] } };
}

const STATS = '/x/lab/dns/stats';

function stub(on: boolean, answer: Stats = stats()) {
  const replies: Record<string, unknown> = {
    '/api/c/lab/r/pods': PODS,
    '/api/c/lab/nav': menu(on),
    '/api/preferences': { rail: { barCount: 1, bars: [], hidden: [], tiles: {} }, columns: { kinds: {} } },
    '/api/c/lab/namespaces': { state: 'ok', items: [{ name: 'kube-system' }, { name: 'shop' }] },
    [STATS]: answer,
  };
  const fetch = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const key = url.split('?')[0] ?? url;
    if (!(key in replies)) {
      return Promise.resolve(new Response(JSON.stringify({ code: 'not_found', message: key }), { status: 404, headers: { 'Content-Type': 'application/json' } }));
    }
    return Promise.resolve(new Response(JSON.stringify(replies[key]), { status: 200, headers: { 'Content-Type': 'application/json' } }));
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

const statsCalls = (fetch: ReturnType<typeof stub>) => fetch.mock.calls.filter(([u]) => String(u).startsWith(STATS));

function mountList() {
  const router = createMemoryRouter([{ path: '/c/:cluster/:kind', element: <ResourceList /> }], { initialEntries: ['/c/lab/pods'] });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <ShellProvider extensions={[dns]}>
        <RouterProvider router={router} />
      </ShellProvider>
    </QueryClientProvider>,
  );
}

function tick() {
  setExtraColumnShown('dns', 'qps', true);
  setExtraColumnShown('dns', 'servfail', true);
}

/** The text of the cell a row draws under a heading. */
function cellText(rowName: string, heading: string): string {
  const table = screen.getByRole('table');
  const headers = within(table).getAllByRole('columnheader');
  const at = headers.findIndex((h) => (h.textContent ?? '').includes(heading));
  const tr = within(table).getByText(rowName).closest('tr');
  if (at < 0 || tr === null) throw new Error(`no ${heading} or no ${rowName}`);
  return tr.querySelectorAll('td, th')[at]?.textContent ?? '';
}

describe("the Pods list's DNS columns", () => {
  it('draws QPS and SERVFAIL % on CoreDNS pods, from one read for both', async () => {
    tick();
    const fetch = stub(true);
    mountList();
    expect(await screen.findByRole('columnheader', { name: /^QPS/ })).toBeTruthy();
    expect(await screen.findByRole('columnheader', { name: /SERVFAIL %/ })).toBeTruthy();
    await waitFor(() => {
      expect(cellText('coredns-aaaa-1', 'QPS')).toBe('131');
    });
    expect(cellText('coredns-aaaa-1', 'SERVFAIL %')).toBe('6.4 %');
    expect(cellText('coredns-aaaa-2', 'QPS')).toBe('9.3');
    expect(cellText('coredns-aaaa-2', 'SERVFAIL %')).toBe('0.2 %');
    expect(cellText('coredns-aaaa-3', 'QPS')).toBe('-');
    expect(statsCalls(fetch)).toHaveLength(1);
    expect(String(statsCalls(fetch)[0]?.[0])).toBe('/x/lab/dns/stats?span=15m');
  });

  it('leaves every other pod without an answer', async () => {
    tick();
    stub(true);
    mountList();
    await waitFor(() => {
      expect(cellText('coredns-aaaa-1', 'QPS')).toBe('131');
    });
    expect(cellText('kube-proxy-bbbb', 'QPS')).toBe('');
    expect(cellText('kube-proxy-bbbb', 'SERVFAIL %')).toBe('');
    expect(cellText('web-cccc', 'QPS')).toBe('');
    expect(cellText('web-cccc', 'SERVFAIL %')).toBe('');
  });

  it('draws no column and reads nothing while the extra is off', async () => {
    tick();
    const off = stub(false);
    mountList();
    await screen.findByText('coredns-aaaa-1');
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.queryByRole('columnheader', { name: /^QPS/ })).toBeNull();
    expect(screen.queryByRole('columnheader', { name: /SERVFAIL %/ })).toBeNull();
    expect(statsCalls(off)).toHaveLength(0);

    // The same list with the extra on draws them: the absence above is the switch's.
    cleanup();
    stub(true);
    mountList();
    expect(await screen.findByRole('columnheader', { name: /^QPS/ })).toBeTruthy();
  });

  it('reads nothing until the list is open', async () => {
    tick();
    const fetch = stub(true);
    // The extension handed to the console, the list not drawn.
    render(
      <QueryClientProvider client={createQueryClient()}>
        <ShellProvider extensions={[dns]}>
          <p>elsewhere</p>
        </ShellProvider>
      </QueryClientProvider>,
    );
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(statsCalls(fetch)).toHaveLength(0);

    cleanup();
    mountList();
    await screen.findByRole('columnheader', { name: /^QPS/ });
    expect(statsCalls(fetch)).toHaveLength(1);
  });

  it('answers nothing in a state other than read', () => {
    expect(cellsFrom('lab', stats({ state: 'no-prometheus', pods: [] }), 'qps')).toEqual({});
    expect(cellsFrom('lab', stats({ state: 'unreadable' }), 'servfail')).toEqual({});
  });

  it('grades SERVFAIL as the page does and leads to the page at 15 minutes', () => {
    const cells = cellsFrom('lab', stats(), 'servfail');
    expect(cells['kube-system/coredns-aaaa-1']).toMatchObject({ text: '6.4 %', tone: 'bad', href: '/c/lab/x/dns?span=15m' });
    expect(cells['kube-system/coredns-aaaa-2']?.tone).toBeUndefined();
    expect(cellsFrom('lab', stats({ pods: [{ pod: 'coredns-aaaa-1', figures: fig({ servfail: 0.02 }) }] }), 'servfail')['kube-system/coredns-aaaa-1']?.tone).toBe('warn');
  });
});
