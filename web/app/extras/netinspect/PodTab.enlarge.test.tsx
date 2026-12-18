import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { formatClock } from '../../../ui/src/components/instant';

import { installKeyboardStack } from '../../../ui/src/keyboard/stack';
import { Shortcuts } from '../../../ui/src/pages/object/Shortcuts';
import { ShellProvider } from '../../../ui/src/shell/ShellContext';
import { podPath, type FlowRow, type Flows, type PeerView, type PodAnswer, type RuleView } from './data';
import { netinspect } from './extension';
import { PodView } from './PodTab';

let release: () => void = () => undefined;
beforeAll(() => {
  release = installKeyboardStack();
});
afterAll(() => release());
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const pods = (selector: string, ns: string, n = 3): PeerView => ({ kind: 'pods', label: `pods ${selector} in namespace ${ns}`, pods: n, namespaces: [ns] });
const rule = (i: number, peer: PeerView, ports: string[]): RuleView => ({ namespace: 'shop', name: `pol-${String(i)}`, kind: 'allow', rule: i, text: '', peers: [peer], ports });

/** Seven peers on ingress: the small graph folds them by namespace, the large one draws each. */
const ANSWER: PodAnswer = {
  mode: 'rules',
  complete: true,
  notes: [],
  cni: { name: 'Cilium', enforces: 'yes', detail: '' },
  unevaluated: [],
  pod: { namespace: 'shop', name: 'api-0', workload: 'api', ip: '10.0.0.10', in: true, out: true, hostNetwork: false, policies: 2 },
  ingress: {
    isolated: true,
    policies: [{ namespace: 'shop', name: 'pol-1' }],
    rules: Array.from({ length: 7 }, (_, i) => rule(i + 1, pods(`app=client-${String(i)}`, i < 4 ? 'shop' : 'edge'), [`${String(8000 + i)}/TCP`])),
  },
  egress: { isolated: true, policies: [{ namespace: 'shop', name: 'pol-9' }], rules: [rule(9, pods('app=ledger-db', 'payments', 1), ['5432/TCP'])] },
};

const row = (from: string, to: string, port: number, verdict: string, count: number): FlowRow => ({ from, to, port, protocol: 'TCP', verdict, deniedBy: verdict === 'DROPPED' ? ['shop/deny-batch'] : [], count, last: '2026-03-11T09:38:00Z' });
const flows = (rows: FlowRow[], over: Partial<Flows> = {}): Flows => ({ mode: 'observed', source: 'hubble', state: 'read', window: 0, live: true, read: 10, narrowed: false, truncated: false, forwarded: 0, dropped: 0, rows, edges: [], ...over });

/** What Goldmane answers: a period, never live, whatever was asked. */
const calico = (url: string): Partial<Flows> => ({ source: 'calico', live: false, window: Number(new URL(url, 'http://x').searchParams.get('window') ?? '300') || 300 });

function stubFlows(source: 'hubble' | 'calico' = 'hubble'): ReturnType<typeof vi.fn> {
  const fetch = vi.fn((input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
    const json = (body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    if (url.startsWith('/x/kind/netinspect/flows')) {
      const longer = url.includes('window=900');
      return json(
        flows([
          row('shop/web-1', 'shop/api-0', 8080, 'FORWARDED', longer ? 900 : 120),
          row('jobs/batch-1', 'shop/api-0', 8080, 'DROPPED', 4),
          row('shop/api-0', 'payments/ledger-db-0', 5432, 'FORWARDED', 60),
          row('shop/web-1', 'shop/cart-0', 6379, 'FORWARDED', 999),
        ], source === 'calico' ? calico(url) : { oldest: '2026-03-11T09:21:00Z' }),
      );
    }
    // The Flow UI buttons read their own list: left pending.
    return new Promise<Response>(() => undefined);
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

function mount(answer: PodAnswer = ANSWER): void {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <PodView cluster="kind" answer={answer} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const dialog = () => document.querySelector('[data-pod-enlarged]');
const inDialog = (selector: string) => [...(dialog()?.querySelectorAll(selector) ?? [])];

describe('the enlarged pod picture', () => {
  it('opens from the small graph in a dialog, larger and with every peer, and Escape closes it', async () => {
    stubFlows();
    mount();
    expect(document.querySelectorAll('[data-mini-graph] [data-arrow][data-side="ingress"]')).toHaveLength(2);
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    expect(dialog()).not.toBeNull();
    expect(document.querySelector('[role="dialog"]')?.textContent).toContain('api-0');
    const big = inDialog('[data-large-graph] [data-arrow][data-side="ingress"]');
    expect(big).toHaveLength(7);
    expect(big[0]?.querySelector('[data-arrow-name]')?.textContent).toBe('app=client-4 · edge');
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(dialog()).toBeNull());
  });

  it('opens on a press of the graph itself, not on a press of an arrow', () => {
    stubFlows();
    mount();
    fireEvent.click(document.querySelector('[data-mini-graph] [data-arrow][data-side="egress"]') as Element);
    expect(dialog()).toBeNull();
    fireEvent.click(document.querySelector('[data-mini-graph]') as Element);
    expect(dialog()).not.toBeNull();
  });

  it('lights and fixes an arrow in the dialog, and the first Escape lets go of it only', async () => {
    stubFlows();
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    const arrow = inDialog('[data-arrow][data-side="ingress"]')[0] as Element;
    fireEvent.mouseEnter(arrow);
    expect(inDialog('[data-direction="ingress"] [data-flow]').filter((r) => r.getAttribute('data-highlight') === 'on')).toHaveLength(1);
    fireEvent.click(arrow);
    fireEvent.mouseLeave(arrow);
    expect(arrow.getAttribute('aria-pressed')).toBe('true');
    expect(inDialog('[data-direction="ingress"] [data-flow]')).toHaveLength(1);
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(arrow.getAttribute('aria-pressed')).toBe('false');
    expect(dialog()).not.toBeNull();
    expect(inDialog('[data-direction="ingress"] [data-flow]')).toHaveLength(7);
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(dialog()).toBeNull());
  });

  it('filters both directions and the flows from one field', async () => {
    stubFlows();
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(inDialog('[data-pod-flow]')).toHaveLength(3));
    fireEvent.change(dialog()?.querySelector('input[name="podq"]') as Element, { target: { value: '5432' } });
    expect(inDialog('[data-direction="ingress"] [data-flow]')).toHaveLength(0);
    expect(inDialog('[data-direction="egress"] [data-flow]')).toHaveLength(1);
    expect(inDialog('[data-pod-flow]').map((r) => r.getAttribute('data-verdict'))).toEqual(['FORWARDED']);
  });

  it('follows Hubble live, with no period, says since when, and reads again while open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = stubFlows('hubble');
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(inDialog('[data-pod-flow]')).toHaveLength(3));
    expect(dialog()?.querySelector('[data-pod-flow-counts]')?.textContent).toBe('1804');
    expect(dialog()?.querySelector('[data-flow-windows]')).toBeNull();
    expect(dialog()?.querySelector('[data-flow-live]')?.textContent).toContain('Live');
    const since = dialog()?.querySelector('[data-pod-flows-since]');
    expect(since?.textContent).toBe(`since ${formatClock('2026-03-11T09:21:00Z', { seconds: false })}`);
    expect(since?.getAttribute('title')).toContain('2026');
    const reads = () => fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/x/kind/netinspect/flows'));
    expect(reads()).toEqual(['/x/kind/netinspect/flows?ns=shop&window=live']);
    await vi.advanceTimersByTimeAsync(5_000);
    await waitFor(() => expect(reads()).toHaveLength(2));
    expect(reads()[1]).toBe('/x/kind/netinspect/flows?ns=shop&window=live');
    const first = inDialog('[data-pod-flow]')[0] as Element;
    fireEvent.click(first);
    expect(first.getAttribute('aria-selected')).toBe('true');
  });

  it('stops following when a live read fails, keeps the last rows dimmed, and follows again from the retry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let fail = false;
    const fetch = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      if (!url.startsWith('/x/kind/netinspect/flows')) return new Promise<Response>(() => undefined);
      if (fail) return Promise.resolve(new Response('upstream gone', { status: 502 }));
      return Promise.resolve(
        new Response(JSON.stringify(flows([row('shop/web-1', 'shop/api-0', 8080, 'FORWARDED', 120)], { oldest: '2026-03-11T09:21:00Z' })), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    });
    vi.stubGlobal('fetch', fetch);
    const reads = () => fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/x/kind/netinspect/flows'));
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-live]')).not.toBeNull());
    fail = true;
    await vi.advanceTimersByTimeAsync(5_000);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-failed]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-flow-live]')).toBeNull();
    // The last rows stay, dimmed, with how far back they reached.
    expect(dialog()?.querySelector('[data-pod-flows-stale]')?.className).toContain('opacity-60');
    expect(dialog()?.querySelector('[data-pod-flows-since]')?.textContent).toBe(`since ${formatClock('2026-03-11T09:21:00Z', { seconds: false })}`);
    expect(inDialog('[data-pod-flow]')).toHaveLength(1);
    expect(reads()).toHaveLength(2);
    // Stopped: no read on the timer while it stays failed.
    await vi.advanceTimersByTimeAsync(20_000);
    expect(reads()).toHaveLength(2);
    fail = false;
    fireEvent.click(dialog()?.querySelector('[data-flow-retry]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-live]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-flow-failed]')).toBeNull();
    expect(dialog()?.querySelector('[data-pod-flows-stale]')).toBeNull();
    expect(dialog()?.querySelector('[data-pod-flows-panel] > div:last-child')?.className ?? '').not.toContain('opacity-60');
    expect(reads()).toHaveLength(3);
    await vi.advanceTimersByTimeAsync(5_000);
    await waitFor(() => expect(reads()).toHaveLength(4));
  });

  it('drops the partial note when another period fails over a partial read', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let fail = false;
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
        if (!url.startsWith('/x/kind/netinspect/flows')) return new Promise<Response>(() => undefined);
        if (fail) return Promise.resolve(new Response('upstream gone', { status: 502 }));
        return Promise.resolve(
          new Response(JSON.stringify(flows([row('shop/web-1', 'shop/api-0', 8080, 'FORWARDED', 120)], { ...calico(url), partial: true, unavailable: ['node-b'] })), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        );
      }),
    );
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-windows] [data-pod-flows-partial]')).not.toBeNull());
    // A period read, another, then back once the first is stale: its answer is
    // held, and reading it again fails over it.
    const pick = async (w: string) => {
      fireEvent.click(dialog()?.querySelector(`[data-flow-windows] [data-window="${w}"]`) as Element);
      await waitFor(() => expect(dialog()?.querySelector(`[data-window="${w}"]`)?.getAttribute('aria-pressed')).toBe('true'));
    };
    await pick('900');
    await pick('3600');
    await vi.advanceTimersByTimeAsync(61_000);
    fail = true;
    fireEvent.click(dialog()?.querySelector('[data-flow-windows] [data-window="900"]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-failed]')).not.toBeNull());
    // The rows drawn are the held answer, stale: what it missed is not the failed read's to say.
    expect(dialog()?.querySelector('[data-pod-flows-notes]')).toBeNull();
  });

  it('does not follow a live read the source answered with a failure, and reads it again from the retry', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      if (!url.startsWith('/x/kind/netinspect/flows')) return new Promise<Response>(() => undefined);
      return Promise.resolve(
        new Response(JSON.stringify(flows([], { state: 'unreachable', detail: 'kube-system/hubble-relay did not answer', oldest: '2026-03-11T09:21:00Z' })), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    });
    vi.stubGlobal('fetch', fetch);
    const reads = () => fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/x/kind/netinspect/flows'));
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flows-state="unreachable"]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-flow-live]')).toBeNull();
    // A source that failed has no rows to say how far back they reach.
    expect(dialog()?.querySelector('[data-pod-flows-since]')).toBeNull();
    expect(dialog()?.querySelector('[data-flow-failed]')).toBeNull();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(reads()).toHaveLength(1);
    fireEvent.click(dialog()?.querySelector('[data-flow-retry]') as Element);
    await waitFor(() => expect(reads()).toHaveLength(2));
  });

  it('draws no + on a live read, which always holds more, and marks since on a read the deadline cut', async () => {
    let over: Partial<Flows> = { truncated: true, oldest: '2026-03-11T09:21:00Z' };
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
        if (!url.startsWith('/x/kind/netinspect/flows')) return new Promise<Response>(() => undefined);
        return Promise.resolve(
          new Response(JSON.stringify(flows([row('shop/web-1', 'shop/api-0', 8080, 'FORWARDED', 120)], over)), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        );
      }),
    );
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-live]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-pod-flow-counts]')?.textContent).toBe('1200');
    expect(dialog()?.querySelector('[data-pod-flows-partial]')).toBeNull();
    expect(dialog()?.querySelector('[data-pod-flows-since]')?.className).toContain('text-muted');
    cleanup();
    over = { truncated: false, partial: true, cut: true, oldest: '2026-03-11T09:21:00Z' };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flows-partial]')).not.toBeNull());
    const since = dialog()?.querySelector('[data-pod-flows-notes]');
    expect(since?.className).toContain('text-warn');
    expect(since?.getAttribute('title')).toContain('partial');
    // The reason is in the text a screen reader reads, not drawn.
    expect(since?.querySelector('.sr-only')?.textContent).toContain('a node did not answer in time');
    // The word on screen, then what follows it: never the word twice.
    expect(since?.textContent).toBe('partial: a node did not answer in time');
    // Nodes Relay could not read are named, the reason said apart from the deadline.
    cleanup();
    over = { truncated: false, partial: true, unavailable: ['node-b'], oldest: '2026-03-11T09:21:00Z' };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flows-partial]')).not.toBeNull());
    const named = dialog()?.querySelector('[data-pod-flows-notes]');
    expect(named?.getAttribute('title')).toContain('partial: 1 node unavailable (node-b)');
    expect(named?.getAttribute('title')).not.toContain('in time');
    expect(named?.textContent).toBe('partial: 1 node unavailable (node-b)');
    // Cut and a node unavailable: two notes, the word said once.
    cleanup();
    over = { truncated: false, partial: true, cut: true, unavailable: ['node-b'], oldest: '2026-03-11T09:21:00Z' };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flows-partial]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-pod-flows-notes]')?.textContent).toBe('partial: a node did not answer in time. 1 node unavailable (node-b)');
    expect(dialog()?.querySelector('[data-flow-live]')).not.toBeNull();
    // A live read with no flow shown, a node unavailable: partial, not an
    // empty read.
    cleanup();
    over = { state: 'empty', rows: [], forwarded: 0, dropped: 0, truncated: false, partial: true, unavailable: ['node-b'], oldest: '' };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flows-partial]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-pod-flows-notes]')?.getAttribute('title')).toContain('partial: 1 node unavailable (node-b)');
    // A period read: the notes beside the periods, a node covering part of it named.
    cleanup();
    over = { source: 'calico', live: false, window: 3600, truncated: false, short: [{ node: 'node-c', from: '2026-03-11T09:21:00Z' }] };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-windows] [data-pod-flows-notes]')).not.toBeNull());
    const short = dialog()?.querySelector('[data-pod-flows-notes]');
    expect(short?.getAttribute('title')).toContain('on node-c');
    expect(short?.className).toContain('text-muted');
    expect(short?.querySelector('.sr-only')?.textContent).toContain('on node-c');
    // A period read that reached the cap still says so.
    cleanup();
    over = { source: 'calico', live: false, window: 300, truncated: true };
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-flow-windows]')).not.toBeNull());
    expect(dialog()?.querySelector('[data-pod-flow-counts]')?.textContent).toBe('1200+');
  });

  it('keeps the periods for Calico, which holds an hour, and reads them again over the period picked', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = stubFlows('calico');
    mount();
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(inDialog('[data-pod-flow]')).toHaveLength(3));
    expect(dialog()?.querySelector('[data-flow-live]')).toBeNull();
    expect(dialog()?.querySelector('[data-pod-flows-since]')).toBeNull();
    expect(dialog()?.querySelector('[data-window="300"]')?.getAttribute('aria-pressed')).toBe('true');
    const reads = () => fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/x/kind/netinspect/flows'));
    // The period it answered is pressed already: no second read for it, and none on a timer.
    fireEvent.click(dialog()?.querySelector('[data-window="300"]') as Element);
    await vi.advanceTimersByTimeAsync(6_000);
    expect(reads()).toEqual(['/x/kind/netinspect/flows?ns=shop&window=live']);
    fireEvent.click(dialog()?.querySelector('[data-window="900"]') as Element);
    await waitFor(() => expect(dialog()?.querySelector('[data-pod-flow-counts]')?.textContent).toBe('9604'));
    expect(dialog()?.querySelector('[data-window="900"]')?.getAttribute('aria-pressed')).toBe('true');
    expect(reads()).toEqual(['/x/kind/netinspect/flows?ns=shop&window=live', '/x/kind/netinspect/flows?ns=shop&window=900']);
  });

  it("keeps a host-network pod's flows, which the flow source names by its node's address", async () => {
    const node = '192.168.1.40';
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
        if (!url.startsWith('/x/kind/netinspect/flows')) return new Promise<Response>(() => undefined);
        const body = flows([row('shop/web-1', node, 9100, 'FORWARDED', 30), row(node, 'kube-system/dns-0', 53, 'FORWARDED', 5), row('shop/web-1', 'shop/cart-0', 6379, 'FORWARDED', 999)]);
        return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
      }),
    );
    mount({ ...ANSWER, pod: { ...ANSWER.pod, name: 'node-exporter-x', ip: node, hostNetwork: true } });
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    await waitFor(() => expect(inDialog('[data-pod-flow]')).toHaveLength(2));
    expect(dialog()?.querySelector('[data-pod-flow-counts]')?.textContent).toBe('350');
  });
});

describe('the Details line', () => {
  it('opens the enlarged view in a dialog rather than another page', async () => {
    const answers: Record<string, unknown> = {
      '/api/c/kind/nav': { state: 'ok', data: { groups: [{ key: 'extra', label: 'Extra', items: [{ text: 'Network Inspector', href: '/c/kind/x/netinspect' }], deferred: false }] } },
      [podPath('kind', 'shop', 'api-0')]: ANSWER,
    };
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
        if (!(url in answers)) return new Promise<Response>(() => undefined);
        return Promise.resolve(new Response(JSON.stringify(answers[url]), { status: 200, headers: { 'Content-Type': 'application/json' } }));
      }),
    );
    const where: string[] = [];
    function Where(): null {
      where.push(useLocation().pathname);
      return null;
    }
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={['/c/kind/pods/shop/api-0']}>
          <ShellProvider extensions={[netinspect]}>
            <Shortcuts identity={{ cluster: 'kind', kind: 'pods', namespace: 'shop', name: 'api-0' }} marks={{ labels: {}, annotations: {} }} />
            <Where />
          </ShellProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const line = await waitFor(() => {
      const found = document.querySelector('[data-shortcut="x.netinspect.pod"] button');
      expect(found).not.toBeNull();
      return found as Element;
    });
    expect(document.querySelector('[data-shortcut="x.netinspect.pod"] a')).toBeNull();
    fireEvent.click(line);
    await waitFor(() => expect(document.querySelector('[data-shortcut-dialog="x.netinspect.pod"] [data-pod-enlarged], [data-shortcut-dialog="x.netinspect.pod"]')).not.toBeNull());
    await waitFor(() => expect(document.querySelector('[data-large-graph]')).not.toBeNull());
    expect(new Set(where)).toEqual(new Set(['/c/kind/pods/shop/api-0']));
  });
});

describe('what the small graph held', () => {
  it('is let go when the dialog opens, so nothing stays pressed behind it', async () => {
    stubFlows();
    mount();
    const small = () => document.querySelector('[data-mini-graph] [data-arrow][data-side="egress"]') as Element;
    fireEvent.click(small());
    expect(small().getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(document.querySelector('[data-enlarge]') as Element);
    expect(small().getAttribute('aria-pressed')).toBe('false');
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(dialog()).toBeNull());
    expect(small().getAttribute('aria-pressed')).toBe('false');
  });
});
