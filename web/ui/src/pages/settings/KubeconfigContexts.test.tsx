import { fireEvent, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetKeyboardStack } from '../../keyboard/stack';
import { mountApp } from '../../testing/harness';

/**
 * Settings › General's list of the kubeconfig's contexts: every file's
 * entries, each joined to its cluster's state and place on the rail, with
 * Remove (off the rail, disconnected) and Add (back, connected).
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
  /** Every GET path, in order. */
  reads?: string[];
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
    const reads: Record<string, unknown> = {
      '/api/session': SESSION,
      '/api/capabilities': { mode, localShell: false },
      '/api/settings': options.settings ?? SETTINGS,
      '/api/kubeconfig/contexts': typeof options.contexts === 'function' ? (options.contexts as () => unknown)() : (options.contexts ?? CONTEXTS),
      '/api/clusters': { state: 'ok', items: clusters },
    };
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

describe('the kubeconfig list', () => {
  it('lists every context of every file, with its cluster state and its act', async () => {
    serve('desktop');
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('lab').textContent).toContain('reachable');
    });
    expect(list().querySelectorAll('tbody tr')).toHaveLength(4);

    const prod = row('prod');
    expect(prod.textContent).toContain('(current)');
    expect(prod.textContent).toContain('config');
    expect(prod.querySelector('td[title]')?.getAttribute('title')).toBe('/home/u/.kube/config');
    expect(prod.textContent).toContain('prod.example:6443');
    expect(prod.textContent).toContain('could not be reached');
    expect(prod.querySelector('button')?.textContent).toBe('Remove');

    expect(row('old').textContent).toContain('disconnected · hidden');
    expect(row('old').querySelector('button')?.textContent).toBe('Add');

    const shadow = row('prod', true);
    expect(shadow.textContent).toContain('shadowed');
    // No act on a shadowed context: its one button is the badge's detail.
    expect([...shadow.querySelectorAll('button')].map((each) => each.closest('[data-detail-tip]') !== null)).toEqual([true]);
    expect(shadow.querySelector('[data-detail-tip] button')?.getAttribute('title')).toBe('prod is taken from an earlier file');
  });

  it('removes a cluster by taking it off the rail and disconnecting it', async () => {
    const sent = serve('desktop');
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('lab').querySelector('button')).not.toBeNull();
    });
    fireEvent.click(row('lab').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/hide', '/api/c/lab/disconnect']);
    });
    // Removed, as the rail's Remove: it stays disconnected across a restart.
    expect(sent[0]?.body).toEqual({ cluster: 'lab', removed: true });
  });

  it('adds a cluster back to the rail and connects it', async () => {
    const sent = serve('desktop');
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('old').querySelector('button')).not.toBeNull();
    });
    fireEvent.click(row('old').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/reveal', '/api/c/old/connect']);
    });
  });

  it('sends no disconnect when the hide is refused, and says it failed', async () => {
    const sent = serve('desktop', { refuse: { '/api/preferences/rail/hide': 500 } });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('lab').querySelector('button')).not.toBeNull();
    });
    fireEvent.click(row('lab').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(row('lab').querySelector('[role="alert"]')).not.toBeNull();
    });
    expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/hide']);
  });

  it('says why when Remove hid the cluster and the disconnect failed', async () => {
    serve('desktop', { fail: { '/api/c/lab/disconnect': 'the console could not drop it' } });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('lab').querySelector('button')).not.toBeNull();
    });
    fireEvent.click(row('lab').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(row('lab').querySelector('[role="alert"]')?.textContent).toBe(
        'Hidden, not disconnected: the console could not drop it',
      );
    });
  });

  it('says why when Add put the cluster back and the connect failed', async () => {
    serve('desktop', { fail: { '/api/c/old/connect': 'dial tcp: i/o timeout' } });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('old').querySelector('button')).not.toBeNull();
    });
    fireEvent.click(row('old').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(row('old').querySelector('[role="alert"]')?.textContent).toBe('Added, not connected: dial tcp: i/o timeout');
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
    mountApp('/settings/general');
    await waitFor(() => {
      expect(row('old').querySelector('button')?.textContent).toBe('Add');
    });
    fireEvent.click(row('old').querySelector('button') as HTMLElement);
    await waitFor(() => {
      expect(sent.map((s) => s.path)).toEqual(['/api/preferences/rail/reveal']);
    });
  });

  it('draws a file that could not be read as a row of its own', async () => {
    serve('desktop', {
      contexts: { state: 'ok', items: [...CONTEXTS.items, { name: '', file: '/home/u/.kube/broken', unreadable: true }] },
    });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(list().querySelector('tr[data-unreadable="/home/u/.kube/broken"]')).not.toBeNull();
    });
    const broken = list().querySelector('tr[data-unreadable="/home/u/.kube/broken"]') as HTMLElement;
    expect(broken.textContent).toContain('unreadable');
    expect(broken.textContent).toContain('broken');
    expect([...broken.querySelectorAll('button')].map((each) => each.closest('[data-detail-tip]') !== null)).toEqual([true]);
    expect(broken.querySelector('[data-detail-tip] button')?.getAttribute('title')).toBe('/home/u/.kube/broken could not be read');
  });

  it('reads the list again while the page is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let contexts = CONTEXTS;
      serve('desktop', { contexts: () => contexts });
      mountApp('/settings/general');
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

  it('is absent where the console is shared, even where nothing is kept', async () => {
    // The not-persistent branch draws the list for the other profiles: only
    // the mode keeps it off here.
    const reads: string[] = [];
    serve('shared', { settings: { ...SETTINGS, info: { ...SETTINGS.info, statePersistent: false } }, reads });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-state-persistent="false"]')).not.toBeNull();
    });
    // Asked for nothing: the section is not mounted, so the list is never read.
    expect(reads).not.toContain('/api/kubeconfig/contexts');
    expect(document.querySelector('[data-kubeconfig]')).toBeNull();
  });

  it('is absent where the console is shared', async () => {
    serve('shared');
    mountApp('/settings/general');
    await waitFor(() => {
      expect(document.querySelector('[data-settings="not-kept"]')).not.toBeNull();
    });
    expect(document.querySelector('[data-kubeconfig]')).toBeNull();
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
  const box = (): HTMLElement => {
    const found = list().querySelector<HTMLElement>('[data-kubeconfig-list]');
    if (found === null) throw new Error('no scrolling frame');
    return found;
  };
  const field = (): HTMLInputElement | null => list().querySelector<HTMLInputElement>('input[type="search"]');
  const names = (): string[] => [...list().querySelectorAll('tbody tr')].map((r) => r.getAttribute('data-context') ?? '');
  /** jsdom lays nothing out: give the frame a size and a scroll offset, as a browser would. */
  const scrolled = (top: number): void => {
    const frame = box();
    Object.defineProperty(frame, 'clientHeight', { configurable: true, value: 240 });
    Object.defineProperty(frame, 'scrollHeight', { configurable: true, value: 462 });
    Object.defineProperty(frame, 'scrollTop', { configurable: true, value: top });
    fireEvent.scroll(frame);
  };

  it('draws no search field at five entries or fewer', async () => {
    serve('desktop', { contexts: many(5), clusters: [] });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(names()).toHaveLength(5);
    });
    expect(field()).toBeNull();
    expect(list().querySelector('[data-kubeconfig-more]')).toBeNull();
  });

  it('filters by context, cluster or file past five entries, and brings every row back when cleared', async () => {
    serve('desktop', { contexts: many(12), clusters: [] });
    mountApp('/settings/general');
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

  it('scrolls inside its frame, with a fade while rows remain below', async () => {
    serve('desktop', { contexts: many(12), clusters: [] });
    mountApp('/settings/general');
    await waitFor(() => {
      expect(names()).toHaveLength(12);
    });
    expect(box().className).toContain('overflow-auto');
    expect(box().className).toMatch(/\bmax-h-/);

    scrolled(0);
    await waitFor(() => {
      expect(list().querySelector('[data-kubeconfig-more]')).not.toBeNull();
    });
    scrolled(222);
    await waitFor(() => {
      expect(list().querySelector('[data-kubeconfig-more]')).toBeNull();
    });
  });
});
