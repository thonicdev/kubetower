import { act, fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * Settings › Clusters: every file's contexts, each joined to its cluster's
 * state, its metrics and its place on the rail, with one switch - off (off the
 * rail, disconnected) and on (back, connected).
 */

afterEach(() => {
  vi.unstubAllGlobals();
  resetKeyboardStack();
});

const SESSION = { identity: 'alice', idleExpiresAt: '2999-01-01T00:00:00Z', absoluteExpiresAt: '2999-01-01T00:00:00Z' };
const SETTINGS = {
  general: {},
  archive: { state: 'absent', reason: { code: 'not_installed', message: 'no archive' } },
  nodeShell: { enabled: false, available: false },
  info: { statePath: '/state', statePersistent: true, kubeconfigFiles: [], listenAddress: '127.0.0.1:5823', withoutPassword: true, version: 'kubetower test', development: false },
};
const CONTEXTS = {
  state: 'ok',
  items: [
    { name: 'prod', file: '/home/u/.kube/config', cluster: 'prod', user: 'admin', server: 'prod.example:6443', current: true },
    { name: 'lab', file: '/home/u/.kube/kind', cluster: 'kind-lab', user: 'kind-lab', server: '127.0.0.1:41234' },
    { name: 'old', file: '/home/u/.kube/config', cluster: 'old', user: 'old', server: 'old.example:6443' },
    { name: 'prod', file: '/home/u/.kube/kind', cluster: 'prod', user: 'kind', server: '127.0.0.1:1', shadowed: true },
  ],
};
const FOUND = { source: '', editable: true, kind: 'prometheus', engine: 'prometheus', address: 'monitoring/kps:9090', transport: 'proxy', detail: 'found' };
const DISCONNECTED = { code: 'cluster_disconnected', message: 'disconnected from the rail' };

interface Sent {
  method: string;
  path: string;
  body: unknown;
}

interface Options {
  /** POST paths answered with this status. */
  refuse?: Record<string, number>;
  /** POST paths answered 200 with a failure envelope. */
  fail?: Record<string, string>;
  settings?: unknown;
  /** The contexts answer, or a function giving it at each read. */
  contexts?: unknown;
  clusters?: { name: string; [key: string]: unknown }[];
  /** What the clusters' read answers instead of them, where it says anything. */
  clustersRead?: () => { status: number; body: unknown } | undefined;
  /** Every GET path, in order. */
  reads?: string[];
  /** What a cluster's metrics source answers; Prometheus otherwise. */
  metrics?: (cluster: string, signal: AbortSignal | undefined) => Promise<Response>;
}

function serve(mode: string, options: Options = {}): Sent[] {
  const sent: Sent[] = [];
  const clusters = options.clusters ?? [
    { name: 'prod', label: 'prod', state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'dial tcp: i/o timeout' } },
    { name: 'lab', label: 'lab', state: 'ok' },
    { name: 'old', label: 'old', state: 'unreachable', reason: DISCONNECTED, hidden: true },
  ];
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url;
    const path = decodeURIComponent(raw.split('?')[0] ?? raw);
    const json = (status: number, body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
    const method = init?.method ?? 'GET';
    if (method === 'POST') {
      sent.push({ method, path, body: init?.body === undefined ? undefined : JSON.parse(String(init.body)) });
      const refused = options.refuse?.[path];
      if (refused !== undefined) {
        return json(refused, { status: refused, title: 'Refused', code: 'internal', detail: 'refused' });
      }
      const failure = options.fail?.[path];
      if (failure !== undefined) {
        return json(200, { state: 'unreachable', reason: { code: 'cluster_unreachable', message: failure } });
      }
      if (path.startsWith('/api/preferences/rail/')) return Promise.resolve(new Response(null, { status: 204 }));
      const name = /^\/api\/c\/([^/]+)\//.exec(path)?.[1] ?? '';
      return json(200, { state: 'ok', data: clusters.find((c) => c.name === name) });
    }
    options.reads?.push(path);
    const asked = /^\/api\/c\/([^/]+)\/metrics\/source$/.exec(path)?.[1];
    if (asked !== undefined) return options.metrics?.(asked, init?.signal ?? undefined) ?? json(200, FOUND);
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/capabilities': { mode, localShell: false },
      '/api/settings': options.settings ?? SETTINGS,
      '/api/kubeconfig/contexts': typeof options.contexts === 'function' ? (options.contexts as () => unknown)() : (options.contexts ?? CONTEXTS),
      '/api/clusters': { state: 'ok', items: clusters },
    };
    const instead = path === '/api/clusters' ? options.clustersRead?.() : undefined;
    if (instead !== undefined) return json(instead.status, instead.body);
    const read = reads[path];
    return read === undefined ? json(404, { status: 404, title: 'Not Found', detail: `no stub for ${path}` }) : json(200, read);
  });
  return sent;
}

function list(): HTMLElement {
  const found = document.querySelector<HTMLElement>('[data-kubeconfig="ok"]');
  if (found === null) throw new Error('no kubeconfig list');
  return found;
}

function row(name: string, shadowed = false): HTMLElement {
  const found = [...list().querySelectorAll<HTMLElement>(`tr[data-context="${name}"]`)].find(
    (one) => one.hasAttribute('data-shadowed') === shadowed,
  );
  if (found === undefined) throw new Error(`no row ${name}`);
  return found;
}

/** Why the switch of a row was refused, where it was. */
function refusal(name: string): Element | null {
  return document.querySelector(`[data-rail-failure="${name}"][role="alert"]`);
}

/** The switch of a row, once drawn. */
function railSwitch(name: string): HTMLElement {
  const found = row(name).querySelector<HTMLElement>('[role="switch"]');
  if (found === null) throw new Error(`no switch for ${name}`);
  return found;
}

describe('the kubeconfig list', () => {
  it('lists every context of every file, with its cluster state and its act', async () => {
    serve('desktop');
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(row('lab').textContent).toContain('reachable');
    });
    expect(list().querySelectorAll('tbody tr')).toHaveLength(4);

    const prod = row('prod');
    expect(prod.textContent).toContain('(current)');
    expect(prod.textContent).toContain('config');
    expect(prod.querySelector('td[title]')?.getAttribute('title')).toBe('/home/u/.kube/config');
    // The cluster's name in the file is a tooltip, where it is another one.
    expect(row('lab').querySelector('[title="Cluster kind-lab"]')?.textContent).toBe('lab');
    expect(prod.querySelector('[title^="Cluster"]')).toBeNull();
    expect(prod.textContent).toContain('prod.example:6443');
    expect(prod.textContent).toContain('could not be reached');
    expect(railSwitch('prod').getAttribute('aria-checked')).toBe('true');

    expect(row('old').textContent).toContain('disconnected');
    expect(railSwitch('old').getAttribute('aria-checked')).toBe('false');

    const shadow = row('prod', true);
    expect(shadow.textContent).toContain('shadowed');
    // No act on a shadowed context: its one button is the badge's detail.
    expect([...shadow.querySelectorAll('button')].map((each) => each.closest('[data-detail-tip]') !== null)).toEqual([true]);
    expect(shadow.querySelector('[data-detail-tip] button')?.getAttribute('title')).toBe('prod is taken from an earlier file');
  });

  it('removes a cluster by taking it off the rail and disconnecting it', async () => {
    const sent = serve('desktop');
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('lab')).toBeTruthy();
    });
    fireEvent.click(railSwitch('lab'));
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/hide', '/api/c/lab/disconnect']);
    });
    // Removed, as the rail's Remove: it stays disconnected across a restart.
    expect(sent[0]?.body).toEqual({ cluster: 'lab', removed: true });
  });

  it('adds a cluster back to the rail and connects it', async () => {
    const sent = serve('desktop');
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('old')).toBeTruthy();
    });
    fireEvent.click(railSwitch('old'));
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/reveal', '/api/c/old/connect']);
    });
  });

  it('sends no disconnect when the hide is refused, and says it failed', async () => {
    const sent = serve('desktop', { refuse: { '/api/preferences/rail/hide': 500 } });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('lab')).toBeTruthy();
    });
    fireEvent.click(railSwitch('lab'));
    await waitFor(() => {
      expect(refusal('lab')).not.toBeNull();
    });
    expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/hide']);
  });

  it('says why when the switch hid the cluster and the disconnect failed', async () => {
    serve('desktop', { fail: { '/api/c/lab/disconnect': 'the console could not drop it' } });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('lab')).toBeTruthy();
    });
    fireEvent.click(railSwitch('lab'));
    await waitFor(() => {
      expect(refusal('lab')?.textContent).toBe(
        'Hidden, not disconnected: the console could not drop it',
      );
    });
  });

  it('says why when the switch put the cluster back and the connect failed', async () => {
    serve('desktop', { fail: { '/api/c/old/connect': 'dial tcp: i/o timeout' } });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('old')).toBeTruthy();
    });
    fireEvent.click(railSwitch('old'));
    await waitFor(() => {
      expect(refusal('old')?.textContent).toBe('Added, not connected: dial tcp: i/o timeout');
    });
  });

  it('adds a hidden cluster that is still connected without connecting it again', async () => {
    const sent = serve('desktop', {
      clusters: [
        { name: 'prod', label: 'prod', state: 'ok' },
        { name: 'lab', label: 'lab', state: 'ok' },
        { name: 'old', label: 'old', state: 'ok', hidden: true },
      ],
    });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(railSwitch('old').getAttribute('aria-checked')).toBe('false');
    });
    fireEvent.click(railSwitch('old'));
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/reveal']);
    });
  });

  it('draws a file that could not be read as a row of its own', async () => {
    serve('desktop', {
      contexts: { state: 'ok', items: [...CONTEXTS.items, { name: '', file: '/home/u/.kube/broken', unreadable: true, reason: { code: 'undecodable', message: 'Line 12: did not find expected key' } }] },
    });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(list().querySelector('tr[data-unreadable="/home/u/.kube/broken"]')).not.toBeNull();
    });
    const broken = list().querySelector('tr[data-unreadable="/home/u/.kube/broken"]') as HTMLElement;
    expect(broken.textContent).toContain('unreadable');
    expect(broken.textContent).toContain('broken');
    expect([...broken.querySelectorAll('button')].map((each) => each.closest('[data-detail-tip]') !== null)).toEqual([true]);
    expect(broken.querySelector('[data-detail-tip] button')?.getAttribute('title')).toBe('/home/u/.kube/broken could not be read');
    // Its path and why, under its row and under no other (#1094).
    const why = [...list().querySelectorAll('[data-why-unreadable]')];
    expect(why.map((each) => [...each.children].map((line) => line.textContent))).toEqual([['/home/u/.kube/broken', 'Line 12: did not find expected key']]);
    expect(broken.nextElementSibling?.contains(why[0] ?? null)).toBe(true);
  });

  it('reads the list again while the page is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let contexts = CONTEXTS;
      serve('desktop', { contexts: () => contexts });
      mountApp('/settings/clusters');
      await waitFor(() => {
        expect(list().querySelectorAll('tbody tr')).toHaveLength(4);
      });
      contexts = { ...CONTEXTS, items: [...CONTEXTS.items, { name: 'new', file: '/home/u/.kube/config', cluster: 'new', user: 'new', server: 'new.example:6443' }] };
      await vi.advanceTimersByTimeAsync(6_000);
      await waitFor(() => {
        expect(row('new').textContent).toContain('new.example:6443');
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it('lists the clusters where the console is shared, with no switch and no kubeconfig read', async () => {
    const reads: string[] = [];
    serve('shared', {
      reads,
      clusters: [{ name: 'in-cluster', label: 'in-cluster', state: 'ok' }],
      metrics: () => Promise.resolve(new Response(JSON.stringify({ ...FOUND, source: 'vm/vmsingle:8428', editable: false }), { headers: { 'Content-Type': 'application/json' } })),
    });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(document.querySelector('[data-context="in-cluster"]')?.textContent).toContain('vm/vmsingle:8428');
    });
    const drawn = document.querySelector('[data-kubeconfig="none"]');
    expect(drawn?.querySelector('[role="switch"]')).toBeNull();
    expect(drawn?.querySelector('[data-cluster-edit]')).toBeNull();
    expect(reads).not.toContain('/api/kubeconfig/contexts');
  });

  it('says the contexts could not be read, and still lists the clusters', async () => {
    serve('desktop', { contexts: { state: 'unreadable', reason: { code: 'unreadable', message: 'no' } } });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(document.querySelector('[data-kubeconfig="failed"] [role="alert"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-context="lab"]')).not.toBeNull();
    expect(document.querySelector('[data-kubeconfig] [role="switch"]')).toBeNull();
  });
});

describe('clusters that could not be read', () => {
  const FAILED = { status: 500, body: { status: 500, title: 'Not read', code: 'internal', detail: 'the registry did not answer' } };
  const unread = (): Promise<HTMLElement> =>
    waitFor(
      () => {
        const found = document.querySelector<HTMLElement>('[data-unread="clusters"][role="alert"]');
        if (found === null) throw new Error('nothing says so');
        return found;
      },
      { timeout: 15_000 },
    );

  it('are said so on a shared console, never as none, and read again on a press', async () => {
    let down = true;
    serve('shared', { clusters: [{ name: 'in-cluster', label: 'in-cluster', state: 'ok' }], clustersRead: () => (down ? FAILED : undefined) });
    mountApp('/settings/clusters');
    const said = await unread();
    expect(said.textContent).toContain('The clusters could not be read');
    expect(document.querySelector('[data-kubeconfig-none]')).toBeNull();
    // The rail asks once more as it is drawn; then the reason and the press.
    const again = [...said.querySelectorAll('button')].find((one) => one.textContent === 'Try again') as HTMLButtonElement;
    await waitFor(
      () => {
        expect(again.disabled).toBe(false);
      },
      { timeout: 10_000 },
    );
    expect(said.querySelector('[title]')?.getAttribute('title')).toContain('the registry did not answer');
    down = false;
    fireEvent.click(again);
    await waitFor(() => {
      expect(document.querySelector('[data-context="in-cluster"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-unread]')).toBeNull();
    expect(document.querySelector('table')?.getAttribute('aria-label')).toBe('Clusters');
  }, 20_000);

  it('stay said while they are read again, and are not asked for without end', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const reads: string[] = [];
      serve('shared', { reads, clustersRead: () => FAILED });
      mountApp('/settings/clusters');
      await vi.advanceTimersByTimeAsync(4_000);
      const said = await unread();
      await vi.advanceTimersByTimeAsync(20_000);
      expect(said.isConnected).toBe(true);
      // The page's three attempts, and the rail's as it is drawn.
      expect(reads.filter((path) => path === '/api/clusters').length).toBeLessThanOrEqual(6);
    } finally {
      vi.useRealTimers();
    }
  });

  it('are said so on the desktop, above the contexts that were read', async () => {
    serve('desktop', { clustersRead: () => FAILED });
    mountApp('/settings/clusters');
    await unread();
    expect(list().querySelectorAll('tbody tr')).toHaveLength(4);
    expect(document.querySelector('[data-kubeconfig-none]')).toBeNull();
  }, 20_000);
});

describe('what is open or refused stays when the list is drawn anew', () => {
  /** A window's width that a test turns narrow. */
  function turnable(): () => void {
    let narrow = false;
    const heard = new Set<() => void>();
    vi.stubGlobal('matchMedia', (query: string) => ({
      get matches() {
        return narrow && query.includes('1023');
      },
      addEventListener: (_: string, changed: () => void) => heard.add(changed),
      removeEventListener: (_: string, changed: () => void) => heard.delete(changed),
    }));
    return () => {
      narrow = true;
      act(() => {
        for (const changed of heard) changed();
      });
    };
  }

  it('keeps the window and what was typed, and the refusal of a switch', async () => {
    const turn = turnable();
    serve('desktop', { refuse: { '/api/preferences/rail/hide': 500 } });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(row('lab').querySelector('[data-cluster-edit]')).not.toBeNull();
    });
    fireEvent.click(railSwitch('lab'));
    await waitFor(() => {
      expect(refusal('lab')).not.toBeNull();
    });
    fireEvent.click(row('lab').querySelector('[data-cluster-edit]') as HTMLElement);
    const field = (): HTMLInputElement | null => document.querySelector('[data-cluster-window="lab"] input');
    fireEvent.change(field() as HTMLInputElement, { target: { value: 'vm/typed:8428' } });
    turn();
    await waitFor(() => {
      expect(document.querySelector('ul li[data-context="lab"]')).not.toBeNull();
    });
    expect(field()?.value).toBe('vm/typed:8428');
    expect(refusal('lab')).not.toBeNull();
  });

  it('keeps the field while the cluster stops answering under it', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let down = false;
      const gone = { status: 200, body: { state: 'ok', items: [{ name: 'lab', label: 'lab', state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'timeout' } }] } };
      serve('desktop', { clustersRead: () => (down ? gone : undefined) });
      mountApp('/settings/clusters');
      await waitFor(() => {
        expect(row('lab').querySelector('[data-cluster-edit]')).not.toBeNull();
      });
      fireEvent.click(row('lab').querySelector('[data-cluster-edit]') as HTMLElement);
      const field = (): HTMLInputElement | null => document.querySelector('[data-cluster-window="lab"] input');
      fireEvent.change(field() as HTMLInputElement, { target: { value: 'vm/typed:8428' } });
      down = true;
      await vi.advanceTimersByTimeAsync(31_000);
      await waitFor(() => {
        expect(row('lab').querySelector('[data-cluster-edit]')).toBeNull();
      });
      expect(field()?.value).toBe('vm/typed:8428');
      expect(document.querySelector('[data-cluster-window="lab"] button[type="submit"]')).not.toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('contexts that cannot be read again', () => {
  it('stay listed under the failure, with the window open on them', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let down = false;
      serve('desktop', {
        contexts: () => {
          if (down) throw new TypeError('no network');
          return CONTEXTS;
        },
      });
      mountApp('/settings/clusters');
      await waitFor(() => {
        expect(row('lab').querySelector('[data-cluster-edit]')).not.toBeNull();
      });
      fireEvent.click(row('lab').querySelector('[data-cluster-edit]') as HTMLElement);
      const field = (): HTMLInputElement | null => document.querySelector('[data-cluster-window="lab"] input');
      fireEvent.change(field() as HTMLInputElement, { target: { value: 'vm/typed:8428' } });
      down = true;
      await vi.advanceTimersByTimeAsync(12_000);
      await waitFor(() => {
        expect(document.querySelector('[data-unread="contexts"]')).not.toBeNull();
      });
      expect(document.querySelectorAll('[data-kubeconfig] tbody tr')).toHaveLength(4);
      expect(field()?.value).toBe('vm/typed:8428');
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('a long kubeconfig list', () => {
  const many = (n: number) => ({
    state: 'ok',
    items: Array.from({ length: n }, (_, i) => ({
      name: `ctx-${String(i)}`,
      file: i === 7 ? '/home/u/.kube/paris/lab.yaml' : `/home/u/.kube/f${String(i)}.yaml`,
      cluster: i === 4 ? 'kind-lyon' : `c${String(i)}`,
      server: `s${String(i)}.example:6443`,
    })),
  });
  const field = (): HTMLInputElement | null => list().querySelector<HTMLInputElement>('input[type="search"]');
  const names = (): string[] => [...list().querySelectorAll('tbody tr')].map((r) => r.getAttribute('data-context') ?? '');

  it('draws no search field at five entries or fewer', async () => {
    serve('desktop', { contexts: many(5), clusters: [] });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(names()).toHaveLength(5);
    });
    expect(field()).toBeNull();
  });

  it('filters by context, cluster or file past five entries, and brings every row back when cleared', async () => {
    serve('desktop', { contexts: many(12), clusters: [] });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(names()).toHaveLength(12);
    });
    const input = field();
    if (input === null) throw new Error('no search field');

    fireEvent.change(input, { target: { value: 'CTX-11' } });
    expect(names()).toEqual(['ctx-11']);
    fireEvent.change(input, { target: { value: 'lyon' } });
    expect(names()).toEqual(['ctx-4']);
    fireEvent.change(input, { target: { value: 'paris/' } });
    expect(names()).toEqual(['ctx-7']);

    fireEvent.change(input, { target: { value: 'nothing-like-it' } });
    expect(names()).toEqual([]);
    expect(list().querySelector('[data-kubeconfig-none]')).not.toBeNull();

    fireEvent.change(input, { target: { value: '' } });
    expect(names()).toHaveLength(12);
    expect(list().querySelector('[data-kubeconfig-none]')).toBeNull();
  });

  it('is as tall as its rows: no frame of its own scrolls', async () => {
    serve('desktop', { contexts: many(12), clusters: [] });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(names()).toHaveLength(12);
    });
    expect(list().querySelector('[class*="overflow-auto"], [class*="max-h-"]')).toBeNull();
  });
});

describe('the metrics of several clusters', () => {
  const json = (status: number, body: unknown): Promise<Response> =>
    Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json' } }));
  const some = (n: number, over: (i: number) => object = () => ({})) => ({
    contexts: { state: 'ok', items: Array.from({ length: n }, (_, i) => ({ name: `c${String(i)}`, file: '/k/config', cluster: `c${String(i)}`, server: `s${String(i)}:6443` })) },
    clusters: Array.from({ length: n }, (_, i) => ({ name: `c${String(i)}`, label: `c${String(i)}`, state: 'ok', ...over(i) })),
  });
  const badge = (name: string): string | null | undefined => row(name).querySelector('[data-source-state]')?.getAttribute('data-source-state');

  it('asks no cluster that is disconnected, off the rail or not reachable', async () => {
    const reads: string[] = [];
    const states = [{}, { state: 'unreachable', reason: DISCONNECTED }, { hidden: true }, { state: 'unreachable', reason: { code: 'cluster_unreachable', message: 'timeout' } }, { state: 'pending' }, { state: 'forbidden', reason: { code: 'forbidden', message: 'no' } }];
    serve('desktop', { ...some(6, (i) => states[i] ?? {}), reads });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(badge('c0')).toBe('found');
    });
    expect(reads.filter((path) => path.includes('/metrics/'))).toEqual(['/api/c/c0/metrics/source']);
    for (const name of ['c1', 'c2', 'c3', 'c4', 'c5']) expect(badge(name)).toBeUndefined();
  });

  it('draws the page and the other rows while one does not answer, and says a refusal on its own row', async () => {
    serve('desktop', {
      ...some(4),
      metrics: (cluster) =>
        cluster === 'c0' ? new Promise(() => undefined) : cluster === 'c1' ? json(403, { status: 403, title: 'Refused', code: 'forbidden', detail: 'services is forbidden' }) : json(200, FOUND),
    });
    mountApp('/settings/clusters');
    await waitFor(() => {
      expect(badge('c3')).toBe('found');
      expect(badge('c1')).toBe('failed');
    });
    expect(badge('c0')).toBe('pending');
    expect(badge('c2')).toBe('found');
    expect(row('c1').querySelector('[data-source-state] button')?.getAttribute('title')).toContain('services is forbidden');
    expect(document.querySelectorAll('#page [data-source-state="failed"]')).toHaveLength(1);
  });

  it('asks three at a time, and nothing more once the tab is left', async () => {
    const asked: string[] = [];
    const stopped: string[] = [];
    let running = 0;
    let most = 0;
    const answers = new Map<string, () => void>();
    serve('desktop', {
      ...some(8),
      metrics: (cluster, signal) =>
        new Promise((resolve, reject) => {
          asked.push(cluster);
          running += 1;
          most = Math.max(most, running);
          answers.set(cluster, () => {
            running -= 1;
            resolve(new Response(JSON.stringify(FOUND), { headers: { 'Content-Type': 'application/json' } }));
          });
          signal?.addEventListener('abort', () => {
            running -= 1;
            stopped.push(cluster);
            reject(new DOMException('Aborted', 'AbortError'));
          });
        }),
    });
    const { router } = mountApp('/settings/clusters');
    await waitFor(() => {
      expect(asked).toEqual(['c0', 'c1', 'c2']);
    });
    answers.get('c1')?.();
    await waitFor(() => {
      expect(asked).toEqual(['c0', 'c1', 'c2', 'c3']);
    });
    await router.navigate('/settings/audit');
    await waitFor(() => {
      expect(stopped.sort()).toEqual(['c0', 'c2', 'c3']);
    });
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(asked).toHaveLength(4);
    expect(most).toBe(3);
  });
});
