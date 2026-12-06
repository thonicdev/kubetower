import { QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createQueryClient } from '../../../ui/src/query/client';
import { ResourceList } from '../../../ui/src/pages/resources/ResourceList';
import { setExtraColumnShown } from '../../../ui/src/pages/resources/extraColumnMemory';
import { ShellProvider } from '../../../ui/src/shell/ShellContext';
import { cellsFrom } from './columns';
import { sharedInFlight, sharedStats, type Figures, type Stats } from './data';
import { dns } from './extension';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setExtraColumnShown('dns', 'qps', false);
  setExtraColumnShown('dns', 'servfail', false);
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
      // The name of a CoreDNS pod, in another namespace: not CoreDNS's.
      row('shop/coredns-aaaa-1', 'coredns-aaaa-1', 'shop'),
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

/** The text of the cell a row (`name`, in `namespace`) draws under a heading. */
function cellText(name: string, heading: string, namespace = 'kube-system'): string {
  const table = screen.getByRole('table');
  const headers = within(table).getAllByRole('columnheader');
  const at = headers.findIndex((h) => (h.textContent ?? '').includes(heading));
  const tr = within(table)
    .getAllByText(name)
    .map((el) => el.closest('tr'))
    .find((one) => one !== null && [...one.querySelectorAll('td, th')].some((c) => c.textContent === namespace));
  if (at < 0 || tr === undefined || tr === null) throw new Error(`no ${heading} or no ${namespace}/${name}`);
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
    expect(cellText('web-cccc', 'QPS', 'shop')).toBe('');
    expect(cellText('web-cccc', 'SERVFAIL %', 'shop')).toBe('');
  });

  it('gives nothing to a pod of the same name in another namespace', async () => {
    tick();
    stub(true);
    mountList();
    await waitFor(() => {
      expect(cellText('coredns-aaaa-1', 'QPS')).toBe('131');
    });
    expect(cellText('coredns-aaaa-1', 'QPS', 'shop')).toBe('');
    expect(cellText('coredns-aaaa-1', 'SERVFAIL %', 'shop')).toBe('');
  });

  it('says on each CoreDNS pod why its figures are missing, the reason on hover', async () => {
    tick();
    const detail = 'No Prometheus was found for this cluster';
    stub(true, stats({ state: 'no-prometheus', detail, pods: [{ pod: 'coredns-aaaa-1', figures: null }, { pod: 'coredns-aaaa-2', figures: null }] }));
    mountList();
    await waitFor(() => {
      expect(cellText('coredns-aaaa-2', 'SERVFAIL %')).toBe('Prometheus absent');
    });
    expect(cellText('coredns-aaaa-1', 'QPS')).toBe('-');
    expect(screen.getAllByTitle(`Prometheus absent: ${detail}`).length).toBeGreaterThan(0);
    expect(cellText('web-cccc', 'QPS', 'shop')).toBe('');
  });

  it('draws no column and reads nothing while the extra is off', async () => {
    tick();
    const off = stub(false);
    mountList();
    await screen.findByText('kube-proxy-bbbb');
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

  it('tells a failed read from an empty one', () => {
    const pods = [{ pod: 'coredns-aaaa-1', figures: null }];
    expect(cellsFrom('lab', stats({ state: 'unreadable', detail: 'Prometheus did not answer', pods }), 'servfail')['kube-system/coredns-aaaa-1']).toMatchObject({
      text: 'Unreadable',
      tone: 'warn',
      hint: 'Unreadable: Prometheus did not answer',
    });
    expect(cellsFrom('lab', stats({ state: 'empty', detail: 'no series', pods }), 'servfail')['kube-system/coredns-aaaa-1']).toMatchObject({ text: 'No metrics', hint: 'No metrics: no series' });
    expect(cellsFrom('lab', stats({ state: 'empty', detail: 'no series', pods }), 'servfail')['kube-system/coredns-aaaa-1']?.tone).toBeUndefined();
    // No CoreDNS found: nothing to mark.
    expect(cellsFrom('lab', { state: 'empty', span: '15m', pods: [], upstreams: [] }, 'qps')).toEqual({});
  });

  it('says Unreadable on every kube-system pod when the CoreDNS pods could not be looked for', async () => {
    tick();
    const detail = 'the CoreDNS pods could not be looked for: the server was unable to return a response in the time allotted';
    stub(true, { state: 'unreadable', detail, span: '15m', pods: [], upstreams: [] });
    mountList();
    await waitFor(() => {
      expect(cellText('coredns-aaaa-1', 'SERVFAIL %')).toBe('Unreadable');
    });
    expect(cellText('kube-proxy-bbbb', 'SERVFAIL %')).toBe('Unreadable');
    expect(cellText('coredns-aaaa-3', 'QPS')).toBe('-');
    expect(screen.getAllByTitle(`Unreadable: ${detail}`).length).toBeGreaterThan(0);
    // Another namespace is not where CoreDNS was looked for.
    expect(cellText('web-cccc', 'SERVFAIL %', 'shop')).toBe('');
    // No CoreDNS found is no state to mark: no column.
    expect(cellsFrom('lab', { state: 'empty', span: '15m', pods: [], upstreams: [] }, 'servfail')).toEqual({});
  });

  it('replaces the figures with Unreadable when a later read fails, and draws no column once refused', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      tick();
      const fetch = stub(true);
      let answer: Response | null = null;
      const real = fetch.getMockImplementation();
      fetch.mockImplementation((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
        if (answer !== null && url.startsWith(STATS)) return Promise.resolve(answer.clone());
        return real === undefined ? Promise.reject(new Error('no stub')) : real(input);
      });
      mountList();
      await waitFor(() => {
        expect(cellText('coredns-aaaa-1', 'SERVFAIL %')).toBe('6.4 %');
      });
      answer = new Response(JSON.stringify({ code: 'upstream', message: 'Bad Gateway' }), { status: 502, headers: { 'Content-Type': 'application/json' } });
      await vi.advanceTimersByTimeAsync(16_000);
      await waitFor(() => {
        expect(cellText('coredns-aaaa-1', 'SERVFAIL %')).toBe('Unreadable');
      });
      expect(screen.queryByText('6.4 %')).toBeNull();
      expect(screen.queryByText('131')).toBeNull();
      // Refused: the core draws no column, and not the last figures either.
      answer = new Response(JSON.stringify({ code: 'list_forbidden', message: 'pods are not yours to list' }), { status: 403, headers: { 'Content-Type': 'application/json' } });
      await vi.advanceTimersByTimeAsync(16_000);
      await waitFor(() => {
        expect(screen.queryByRole('columnheader', { name: /SERVFAIL %/ })).toBeNull();
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it('orders the CoreDNS pods by rate when the QPS heading is pressed, the pods with no figure last', async () => {
    tick();
    stub(true);
    mountList();
    const heading = await screen.findByRole('columnheader', { name: /^QPS/ });
    const order = () =>
      within(screen.getByRole('table'))
        .getAllByRole('row')
        .map((tr) => [...tr.querySelectorAll('td, th')].map((c) => c.textContent ?? ''))
        .filter((cells) => cells.some((c) => c.startsWith('coredns-aaaa')) && cells.includes('kube-system'))
        .map((cells) => cells.find((c) => c.startsWith('coredns-aaaa')));
    const control = heading.querySelector('button') ?? heading;
    fireEvent.click(control);
    await waitFor(() => {
      expect(order()).toEqual(['coredns-aaaa-2', 'coredns-aaaa-1', 'coredns-aaaa-3']);
    });
    fireEvent.click(control);
    await waitFor(() => {
      expect(order()).toEqual(['coredns-aaaa-1', 'coredns-aaaa-2', 'coredns-aaaa-3']);
    });
  });

  it('shares a read only while it is in flight, and keeps nothing after', async () => {
    const fetch = stub(true);
    const [a, b] = [sharedStats('lab', '15m'), sharedStats('lab', '15m')];
    expect(a).toBe(b);
    expect(sharedInFlight()).toBe(1);
    await a;
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(sharedInFlight()).toBe(0);
    await sharedStats('lab', '15m');
    expect(statsCalls(fetch)).toHaveLength(2);
  });

  it('grades SERVFAIL as the page does and leads to the page at 15 minutes', () => {
    const cells = cellsFrom('lab', stats(), 'servfail');
    expect(cells['kube-system/coredns-aaaa-1']).toMatchObject({ text: '6.4 %', tone: 'bad', href: '/c/lab/x/dns?span=15m' });
    expect(cells['kube-system/coredns-aaaa-2']?.tone).toBeUndefined();
    expect(cellsFrom('lab', stats({ pods: [{ pod: 'coredns-aaaa-1', figures: fig({ servfail: 0.02 }) }] }), 'servfail')['kube-system/coredns-aaaa-1']?.tone).toBe('warn');
  });
});
