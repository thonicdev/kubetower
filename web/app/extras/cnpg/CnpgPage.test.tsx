import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, MemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { REFRESH_MS, clusterQuery, overviewQuery, type Overview, type Source, type Summary } from './data';
import { cnpg } from './index';
import { roleCells } from './extension';
import PostgresTab from './PostgresTab';
import { plates } from './figures';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/**
 * The page mounted the way the console mounts it, with a fetch stub standing
 * in for `extras/cnpg`. Every body is the shape the Go route writes.
 */
type Replies = Record<string, { status?: number; body: unknown }>;

function stub(replies: Replies): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      asked.push(url);
      const reply = replies[url];
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
      return Promise.resolve(new Response(JSON.stringify(reply.body), { status: reply.status ?? 200, headers: { 'Content-Type': 'application/json' } }));
    }),
  );
  return asked;
}

function mount(path = 'x/cnpg') {
  const router = createMemoryRouter(
    [
      { path: 'c/:cluster', children: cnpg.routes },
      { path: 'w/c/:cluster', children: cnpg.windows ?? [] },
    ],
    { initialEntries: [path.startsWith('/') ? path : `/c/kind/${path}`] },
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchInterval: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const OVERVIEW = '/x/kind/cnpg/';
const NOW = '2026-11-11T12:00:00Z';

function summary(name: string, over: Partial<Summary> = {}): Summary {
  return {
    namespace: 'db',
    name,
    phase: 'Cluster in healthy state',
    health: 'healthy',
    expected: 3,
    ready: 3,
    primary: `${name}-1`,
    timeline: 1,
    instances: [
      { name: `${name}-1`, role: 'primary', state: 'healthy', timeline: 1 },
      { name: `${name}-2`, role: 'replica', state: 'healthy', timeline: 1 },
      { name: `${name}-3`, role: 'replica', state: 'healthy', timeline: 1 },
    ],
    archive: { state: 'ok' },
    backup: { state: 'ok', expected: true, late: false, lastSuccess: '2026-11-11T10:00:00Z', scheduled: 1, recent: [], total: 1 },
    certs: { state: 'ok', earliest: '2027-01-01T00:00:00Z', list: [] },
    poolers: 0,
    ...over,
  };
}

/** What the head says, part by part. */
const head = () => [...document.querySelectorAll('[data-total], [data-part]')].map((e) => e.textContent);

function overview(clusters: Summary[], over: Partial<Overview> = {}): Overview {
  return {
    now: NOW,
    complete: true,
    counts: {
      clusters: clusters.length,
      healthy: clusters.filter((c) => c.health === 'healthy').length,
      degraded: clusters.filter((c) => c.health === 'degraded' || c.health === 'failing').length,
      switchover: clusters.filter((c) => c.health === 'switchover').length,
      archiveFailing: clusters.filter((c) => c.archive.state === 'failing').length,
      backupLate: clusters.filter((c) => c.backup.late).length,
      notBackedUp: 0,
      certsSoon: 0,
    },
    clusters,
    sources: [],
    staleAfterHours: 24,
    certWarnDays: 7,
    ...over,
  };
}

describe('the Postgres (CNPG) page', () => {
  it('draws not installed, refused, failed and empty four different ways', async () => {
    stub({ [OVERVIEW]: { status: 404, body: { code: 'kind_unknown', message: 'CloudNativePG is not installed on this cluster: …' } } });
    mount();
    expect((await screen.findByText('CloudNativePG is not installed.')).closest('[data-state]')?.getAttribute('data-state')).toBe('absent');
    cleanup();

    stub({ [OVERVIEW]: { status: 403, body: { code: 'list_forbidden', message: 'CloudNativePG is installed on this cluster, and you may not list its Clusters.' } } });
    mount();
    const refused = await screen.findByText(/you may not list its Clusters/);
    expect(refused.closest('[data-state]')?.getAttribute('data-state')).toBe('refused');
    expect(screen.getByText(/apiGroups: \[postgresql.cnpg.io\]/)).toBeTruthy();
    cleanup();

    stub({ [OVERVIEW]: { status: 502, body: { code: 'list_failed', message: "CloudNativePG's Clusters could not be listed." } } });
    mount();
    await screen.findByText(/could not be listed/);
    expect(document.querySelector('[data-state]')).toBeNull();
    cleanup();

    stub({ [OVERVIEW]: { body: overview([]) } });
    mount();
    await screen.findByText(/^No Postgres cluster/);
    expect(document.querySelector('[data-cluster-card]')).toBeNull();
  });

  it('reads a refused kind resolution as refused, the API server message in the tooltip', async () => {
    stub({
      [OVERVIEW]: {
        status: 403,
        body: {
          code: 'list_forbidden',
          message: 'You may not read the custom resource definitions, so whether CloudNativePG is installed is unknown.',
          detail: 'customresourcedefinitions is forbidden: User "x" cannot list',
        },
      },
    });
    mount();
    const line = await screen.findByText(/You may not read the custom resource definitions/);
    expect(line.closest('[data-state]')?.getAttribute('data-state')).toBe('refused');
    expect(line.getAttribute('title')).toContain('is forbidden');
    expect(screen.queryByText(/apiGroups: \[postgresql.cnpg.io\]/)).toBeNull();
  });

  it('counts two presses made at once, and Back still leaves for where one came from', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('sick', { health: 'degraded', ready: 2 }), summary('fine')]) } });
    const router = mount('x/cnpg?show=healthy');
    await screen.findByText('fine');
    await act(() => router.navigate('/c/kind/x/cnpg'));
    const chip = screen.getByRole('button', { name: /Degraded/ });
    act(() => {
      chip.click();
      chip.click();
    });
    await waitFor(() => expect(chip.getAttribute('aria-pressed')).toBe('false'));
    expect(router.state.location.search).toBe('');
    // A filter replaces the address it is on: it is not a stop of its own.
    await act(() => router.navigate(-1));
    expect(router.state.location.search).toBe('?show=healthy');
    expect(document.querySelector('[data-part="healthy"]')?.getAttribute('aria-pressed')).toBe('true');
  });

  it('filters the cards from a tile, and back', async () => {
    stub({
      [OVERVIEW]: {
        body: overview([
          summary('sick', { health: 'degraded', ready: 2 }),
          summary('broken-archive', { archive: { state: 'failing', message: 'exit status 2' } }),
          summary('fine'),
        ]),
      },
    });
    const router = mount();
    await screen.findByText('fine');
    expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(3);

    fireEvent.click(screen.getByRole('button', { name: /Degraded/ }));
    await waitFor(() => expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(1));
    expect(router.state.location.search).toBe('?show=degraded');
    expect(document.querySelector('[data-cluster-card="db/sick"]')).not.toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Archive failing/ }));
    await waitFor(() => expect(document.querySelector('[data-cluster-card="db/broken-archive"]')).not.toBeNull());
    expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(1);

    fireEvent.click(screen.getByRole('button', { name: /Archive failing/ }));
    await waitFor(() => expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(3));
  });

  it('draws a thousand by the hundred', async () => {
    const many = Array.from({ length: 1000 }, (_, i) => summary(`pg-${String(i).padStart(4, '0')}`));
    stub({ [OVERVIEW]: { body: overview(many) } });
    mount();
    await screen.findByText('pg-0000');
    expect(document.querySelector('[data-total]')?.textContent).toBe('1000clusters, all healthy');
    expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(100);
    fireEvent.click(screen.getByRole('button', { name: /Show 100 more of 900/ }));
    await waitFor(() => expect(document.querySelectorAll('[data-cluster-card]')).toHaveLength(200));
    // A thousand cards' worth of data on a loaded runner: the bound is what
    // is asserted, not the speed.
  }, 20_000);

  it('says in words what is wrong with each of many, on its tile', async () => {
    const failing = Array.from({ length: 30 }, (_, i) => summary(`pg-${String(i).padStart(2, '0')}`, { archive: { ...summary('x').archive, state: 'failing' } }));
    stub({ [OVERVIEW]: { body: overview([...failing, summary('calm')]) } });
    mount();
    await screen.findByText('pg-00');
    const cards = [...document.querySelectorAll('[data-cluster-card]')];
    expect(cards).toHaveLength(31);
    expect(cards.filter((e) => !/archive failing/i.test(e.textContent ?? '')).map((e) => e.getAttribute('data-cluster-card'))).toEqual([expect.stringMatching(/\/calm$/)]);
    expect(document.querySelectorAll('[data-troubles]')).toHaveLength(30);
  });

  it('says the backup and the certificates on a tile as well as the archive', async () => {
    const x = summary('x');
    const all = (i: number) =>
      summary(`pg-${String(i).padStart(2, '0')}`, {
        archive: { state: 'failing' },
        backup: { ...x.backup, state: 'late', late: true, lastSuccess: '2026-11-10T05:00:00Z' },
        certs: { state: 'warn', earliest: '2026-11-16T12:00:00Z', list: [] },
      });
    stub({ [OVERVIEW]: { body: overview(Array.from({ length: 30 }, (_, i) => all(i))) } });
    mount();
    await screen.findByText('pg-00');
    const tiles = [...document.querySelectorAll('[data-cluster-card]')].map((e) => [e.querySelector('[data-troubles]')?.textContent, e.querySelector('[data-facts]')?.textContent].join(' / '));
    expect(tiles).toHaveLength(30);
    expect(new Set(tiles)).toEqual(new Set(['WAL archive failing · Certs in 5 d / 3/3 readybackup 31 h ago']));
  });

  it('counts an expired certificate as a failure, and one about to expire as a warning', async () => {
    const certs = (state: 'warn' | 'bad', earliest: string) => ({ certs: { state, earliest, list: [] } });
    stub({ [OVERVIEW]: { body: overview([summary('gone', certs('bad', '2026-11-10T12:00:00Z')), summary('soon', certs('warn', '2026-11-16T12:00:00Z')), summary('fine')]) } });
    mount();
    await screen.findByText('gone');
    expect(head()).toEqual(['3clusters', '1Cert expired', '2Certs < 7 days']);
    expect([...document.querySelectorAll<HTMLElement>('[data-cluster-card]')].map((c) => [c.dataset['clusterCard'], c.dataset['level']])).toEqual([
      ['db/gone', 'bad'],
      ['db/soon', 'warn'],
      ['db/fine', 'ok'],
    ]);
  });

  it('draws the instances in the worst state where there are too many, and counts them all', async () => {
    const instances = Array.from({ length: 11 }, (_, i) => ({ name: `big-${String(i + 1)}`, role: i === 0 ? ('primary' as const) : ('replica' as const), state: i === 10 ? ('failed' as const) : ('healthy' as const), timeline: 1 }));
    stub({ [OVERVIEW]: { body: overview([summary('big', { health: 'degraded', instances, expected: 11, ready: 10 }), summary('small')]) } });
    mount();
    await screen.findByText('big');
    const card = document.querySelector('[data-cluster-card="db/big"]');
    expect([...(card?.querySelectorAll('[data-plate]') ?? [])].map((e) => e.getAttribute('data-plate')).sort()).toEqual(['bad', 'ok', 'ok', 'ok', 'ok']);
    expect(card?.textContent).toContain('10/11 ready');
    expect(card?.querySelector('a')?.title).toContain('big-11: replica, failed');
  });

  it('gives a floor, not a count, where the list was cut short', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('a'), summary('b')], { complete: false }) } });
    mount();
    await screen.findByText('a');
    expect(head()).toEqual(['≥ 2clusters']);
  });

  it('puts what needs a look first, and says what it is', async () => {
    stub({
      [OVERVIEW]: {
        body: overview([
          summary('a-fine'),
          summary('b-moving', { health: 'switchover', phaseReason: 'Switching over to b-moving-2', target: 'b-moving-2' }),
          summary('c-late', { backup: { ...summary('x').backup, state: 'late', late: true } }),
          summary('d-alone', { archive: { state: 'none' }, backup: { ...summary('x').backup, state: 'none', expected: false } }),
          summary('e-sick', { health: 'degraded', instances: [{ name: 'e-sick-1', role: 'primary', state: 'healthy' }, { name: 'e-sick-2', role: 'replica', state: 'failed' }] }),
        ]),
      },
    });
    mount();
    await screen.findByText('a-fine');
    const cards = [...document.querySelectorAll<HTMLElement>('[data-cluster-card]')];
    expect(cards.map((c) => [c.dataset['clusterCard'], c.dataset['level']])).toEqual([
      ['db/e-sick', 'bad'],
      ['db/c-late', 'warn'],
      ['db/b-moving', 'busy'],
      ['db/a-fine', 'ok'],
      ['db/d-alone', 'ok'],
    ]);
    expect(cards[0]?.textContent).toContain('e-sick-2 failed');
    expect(cards[2]?.textContent).toContain('Switching over to b-moving-2');
    expect(cards[4]?.textContent).toContain('not backed up');
  });

  it('puts a degraded cluster before those whose archive alone fails, however many', async () => {
    const archive = { state: 'failing' as const, message: 'exit status 2' };
    const sick = summary('z-sick', { health: 'degraded', instances: [{ name: 'z-sick-1', role: 'primary', state: 'healthy' }, { name: 'z-sick-2', role: 'replica', state: 'failed' }] });
    stub({ [OVERVIEW]: { body: overview([...Array.from({ length: 9 }, (_, i) => summary(`a-${String(i)}`, { archive })), sick]) } });
    mount();
    await screen.findByText('z-sick');
    expect(document.querySelector<HTMLElement>('[data-cluster-card]')?.dataset['clusterCard']).toBe('db/z-sick');
  });

  it('says on its tile that a backup failed, and why, the whole message in the tooltip', async () => {
    const why = `upload of the base backup failed: ${'connection reset by peer, '.repeat(6)}gave up`;
    const lost = summary('orders', {
      archive: { state: 'failing', message: 'archive command failed with exit code 1' },
      backup: { state: 'failing', expected: true, late: false, scheduled: 1, recent: [], total: 1, message: why },
    });
    const alone = summary('stock', { backup: { ...lost.backup } });
    stub({ [OVERVIEW]: { body: overview([lost, alone]) } });
    mount();
    await screen.findByText('orders');
    const tile = (name: string) => document.querySelector(`[data-cluster-card="db/${name}"]`);
    const title = (name: string) => tile(name)?.closest('[title]')?.getAttribute('title') ?? tile(name)?.querySelector('[title]')?.getAttribute('title');
    expect(tile('stock')?.textContent).toContain(`Backup failed · ${why.slice(0, 40)}`);
    expect(tile('stock')?.textContent).not.toContain('gave up');
    expect(tile('orders')?.textContent).toContain('WAL archive failing · archive command failed with exit code 1 · Backup failed');
    expect(title('orders')?.split('\n')).toEqual(expect.arrayContaining(['WAL archive failing: archive command failed with exit code 1', `Backup failed: ${why}`]));
  });

  it('says a late backup where nothing fails, and all healthy where nothing is late', async () => {
    const late = { ...summary('x').backup, state: 'late' as const, late: true, lastSuccess: '2026-11-08T10:00:00Z' };
    stub({ [OVERVIEW]: { body: overview([summary('a', { backup: late }), summary('b'), summary('c')]) } });
    mount();
    await screen.findByText('a');
    expect(head()).toEqual(['3clusters', '1Backup > 1 day']);
    expect(document.querySelector('[data-cluster-card="db/a"]')?.textContent).toMatch(/Late backup.*backup 3 d ago/);
    cleanup();
    stub({ [OVERVIEW]: { body: overview([summary('b'), summary('c', { backup: { ...late, state: 'none', late: false } })]) } });
    mount();
    await screen.findByText('b');
    expect(head()).toEqual(['2clusters, all healthy', '1Not backed up']);
  });

  // What the server answers of a cluster no Backup of which it found.
  const found = { expected: true, scheduled: 1, recent: [], total: 0 };
  const never = { ...found, state: 'never' as const, late: true };
  const none = { ...found, state: 'none' as const, expected: false, late: false, scheduled: 0 };
  const source = (over: Partial<Source>): Source => ({ kind: 'backups.postgresql.cnpg.io', state: 'read', complete: true, ...over });

  it.each([
    ['refused', [source({ state: 'refused', complete: false })]],
    ['failed', [source({ state: 'failed', complete: false })]],
    ['cut short', [source({ complete: false })]],
    ['read, their schedules refused', [source({}), source({ kind: 'scheduledbackups.postgresql.cnpg.io', state: 'refused', complete: false })]],
  ])('says backups are not read, neither failed nor absent, where they were %s', async (_, sources) => {
    stub({ [OVERVIEW]: { body: overview([summary('a', { backup: never }), summary('b', { backup: none }), summary('c')], { sources }) } });
    mount();
    await screen.findByText('a');
    expect(head()).toEqual(['3clusters, all healthy']);
    const cards = [...document.querySelectorAll<HTMLElement>('[data-cluster-card]')];
    expect(cards.map((c) => c.dataset['level'])).toEqual(['ok', 'ok', 'ok']);
    expect(cards.map((c) => c.textContent.includes('backups not read'))).toEqual([true, true, false]);
    expect(cards.map((c) => /no backup yet|not backed up|failed/.test(c.textContent))).toEqual([false, false, false]);
  });

  it('keeps a failure and a late success the operator reports, where the backups were refused', async () => {
    const backup = summary('x').backup;
    stub({
      [OVERVIEW]: {
        body: overview([summary('a', { backup: { ...backup, state: 'failing' } }), summary('b', { backup: { ...backup, state: 'late', late: true } })], { sources: [source({ state: 'refused', complete: false })] }),
      },
    });
    mount();
    await screen.findByText('a');
    expect([...document.querySelectorAll('[data-part]')].map((e) => e.getAttribute('data-part'))).toEqual(['backupFailed', 'backup']);
  });

  it('does not call a first backup still awaited a failed one', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('new', { backup: never }), summary('b')], { sources: [source({})] }) } });
    mount();
    await screen.findByText('new');
    expect(document.querySelector('[data-part="backupFailed"]')).toBeNull();
    const card = document.querySelector<HTMLElement>('[data-cluster-card="db/new"]');
    expect(card?.dataset['level']).toBe('warn');
    expect(card?.textContent).toContain('No backup yet');
  });

  it('says none is backed up where the cluster serves no Backup', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('a', { backup: none })], { sources: [source({ state: 'absent', complete: false })] }) } });
    mount();
    await screen.findByText('a');
    expect(document.querySelector('[data-part="none"]')?.textContent).toBe('1Not backed up');
  });

  it('does not say all healthy where an archive is broken', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('one', { archive: { state: 'failing', message: 'exit status 2' } }), summary('two')]) } });
    mount();
    await screen.findByText('two');
    expect(head()).toEqual(['2clusters', '1Archive failing']);
    expect(document.querySelector('[data-cluster-card="db/one"]')?.textContent).toContain('exit status 2');
  });

  it('draws a plate for each instance, the primary at the top', async () => {
    const instances = [
      { name: 'pg-2', role: 'replica' as const, state: 'failed' as const },
      { name: 'pg-3', role: 'replica' as const, state: 'replicating' as const },
      { name: 'pg-4', role: 'replica' as const, state: 'unknown' as const },
      { name: 'pg-1', role: 'primary' as const, state: 'healthy' as const },
    ];
    stub({ [OVERVIEW]: { body: overview([summary('pg', { health: 'degraded', instances })]) } });
    mount();
    await screen.findByText('pg');
    // Drawn from the bottom up.
    expect([...document.querySelectorAll('[data-plate]')].map((e) => e.getAttribute('data-plate'))).toEqual(['unknown', 'busy', 'bad', 'ok']);
  });

  it('draws no cluster in trouble all in green', async () => {
    const fine = (n: number) => Array.from({ length: n }, (_, i) => ({ name: `pg-${String(i + 1)}`, role: i === 0 ? ('primary' as const) : ('replica' as const), state: 'healthy' as const }));
    stub({
      [OVERVIEW]: {
        body: overview([
          summary('stuck', { health: 'failing', instances: fine(3), expected: 3 }),
          summary('short', { health: 'degraded', instances: fine(2), expected: 3, ready: 2 }),
          summary('growing', { health: 'progressing', instances: fine(2), expected: 3, ready: 2 }),
          summary('fine', { instances: fine(3), expected: 3 }),
        ]),
      },
    });
    mount();
    await screen.findByText('stuck');
    const plates = (name: string) => [...document.querySelectorAll(`[data-cluster-card="db/${name}"] [data-plate]`)].map((e) => e.getAttribute('data-plate')).reverse().join(' ');
    expect(['stuck', 'short', 'growing', 'fine'].map(plates)).toEqual(['unknown unknown unknown', 'ok ok unknown', 'ok ok', 'ok ok ok']);
  });

  it('makes no more plates than a tower draws, however many instances are expected', async () => {
    const huge = summary('huge', { health: 'degraded', expected: 5_000_000_000, ready: 3 });
    expect(plates(huge).length).toBeLessThan(10);
    stub({ [OVERVIEW]: { body: overview([huge]) } });
    mount();
    await screen.findByText('huge');
    expect([...document.querySelectorAll('[data-plate]')].map((e) => e.getAttribute('data-plate')).filter((l) => l === 'unknown')).toHaveLength(4);
    expect(document.querySelector('[data-cluster-card="db/huge"]')?.textContent).toContain('/5');
  });

  it('says once that none is backed up, and gives the certificates their place', async () => {
    const two = [summary('a', { backup: none }), summary('b', { backup: none })];
    stub({ [OVERVIEW]: { body: overview(two) } });
    mount();
    await screen.findByText('a');
    expect(head()).toEqual(['2clusters, all healthy', 'None backed up']);
    expect(document.querySelector('[data-cluster-card="db/a"] [data-facts]')?.textContent).toBe('3/3 readycerts in 51 d');
    cleanup();
    // Of a list cut short, what the others are is not known.
    stub({ [OVERVIEW]: { body: overview(two, { complete: false }) } });
    mount();
    await screen.findByText('a');
    expect(head()).toEqual(['≥ 2clusters', '≥ 2Not backed up']);
    expect(document.querySelector('[data-cluster-card="db/a"]')?.textContent).toContain('not backed up');
  });

  it('keeps the filter on the healthy ones an address asks for, and lets go of it', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('sick', { health: 'degraded' }), summary('fine')]) } });
    const router = mount('x/cnpg?show=healthy');
    await screen.findByText('fine');
    expect(screen.queryByText('sick')).toBeNull();
    expect(screen.getByRole('button', { name: /Healthy/ }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: /2.*clusters/ }));
    await screen.findByText('sick');
    expect(router.state.location.search).toBe('');
  });

  it('draws a cluster with no instance yet, with no broken number', async () => {
    const s = summary('new', { health: 'progressing', instances: [], ready: 0 });
    delete s.primary;
    stub({ [OVERVIEW]: { body: overview([s]) } });
    mount();
    await screen.findByText('new');
    expect(document.querySelector('[data-tower="1"]')?.outerHTML).not.toMatch(/NaN|Infinity/);
    expect(document.querySelector('[data-plate]')?.getAttribute('data-plate')).toBe('off');
  });

  it("says a list cut short and a refused secondary read", async () => {
    stub({
      [OVERVIEW]: {
        body: overview([summary('pg')], {
          complete: false,
          note: 'The list was cut at its limit.',
          sources: [{ kind: 'backups.postgresql.cnpg.io', state: 'refused', note: 'You may not list backups.postgresql.cnpg.io.', complete: false }],
        }),
      },
    });
    mount();
    await screen.findByText('The list was cut at its limit.');
    expect(screen.getByText(/Backups: You may not list/)).toBeTruthy();
  });

  it('reads again every 30 s, only while the page is shown', () => {
    for (const q of [overviewQuery('kind'), clusterQuery('kind', 'db', 'pg')]) {
      expect(q.refetchInterval).toBe(REFRESH_MS);
      expect(q.refetchIntervalInBackground).toBe(false);
    }
  });
});

describe('a cluster page', () => {
  it('leaves the days of the backups unread where they were refused', async () => {
    const body = { now: NOW, summary: summary('pg', { backup: { state: 'never', expected: true, late: true, scheduled: 0, recent: [], total: 0 } }), members: [], conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], commands: [] };
    const page = '/x/kind/cnpg/clusters/db/pg';
    stub({ [page]: { body: { ...body, sources: [{ kind: 'backups.postgresql.cnpg.io', state: 'refused', complete: false }] } } });
    mount('x/cnpg/clusters/db/pg');
    await waitFor(() => expect(document.querySelector('[data-backup-days]')).not.toBeNull());
    const said = screen.getByLabelText('Backups').textContent;
    expect(said).toContain('backups not read');
    expect(said).toContain('Not read');
    expect(said).not.toMatch(/no backup/i);
    cleanup();
    stub({ [page]: { body: { ...body, sources: [{ kind: 'backups.postgresql.cnpg.io', state: 'read', complete: true }] } } });
    mount('x/cnpg/clusters/db/pg');
    await waitFor(() => expect(screen.getByLabelText('Backups').textContent).toContain('No backup in 30 d'));
  });

  it('draws nothing in green of an archive that fails, nor of a cluster in trouble', async () => {
    const body = { now: NOW, members: [], conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [] };
    const page = '/x/kind/cnpg/clusters/db/pg';
    const drawn = () => [...document.querySelectorAll('[data-tower] [data-plate]')].map((e) => e.getAttribute('data-plate'));
    stub({ [page]: { body: { ...body, summary: summary('pg', { health: 'failing', archive: { state: 'failing', message: 'exit status 2' } }) } } });
    mount('x/cnpg/clusters/db/pg');
    expect((await screen.findByText('WAL archive failing')).getAttribute('title')).toBe('exit status 2');
    // Every instance is said to be fine: none is green, and none is accused.
    expect(drawn()).toEqual(['unknown', 'unknown', 'unknown']);
    cleanup();
    const none = summary('pg', { health: 'failing', instances: [], ready: 0 });
    delete none.primary;
    stub({ [page]: { body: { ...body, summary: none } } });
    mount('x/cnpg/clusters/db/pg');
    await screen.findByText('Instances');
    expect(drawn()).toEqual(['unknown', 'unknown', 'unknown']);
  });

  it('counts a disk in its plate once it is measured', () => {
    const s = summary('pg');
    const full = { ...(s.instances[1] as Summary['instances'][number]), data: { claim: 'c', usedBytes: 95, capacityBytes: 100, trustworthy: true } };
    expect(plates(s, [full])).toEqual(['ok', 'bad', 'ok']);
    expect(plates(s)).toEqual(['ok', 'ok', 'ok']);
  });

  it('draws the tower, the members, the timeline and the events', async () => {
    const s = summary('pg');
    stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: {
          now: NOW,
          summary: s,
          members: s.instances.map((i) => ({ ...i, pod: { phase: 'Running', ready: true, restarts: 0, node: 'w1' } })),
          conditions: [{ type: 'Ready', status: 'True' }],
          events: [{ type: 'Normal', reason: 'FailoverTarget', message: 'Failing over from pg-2 to pg-1', at: '2026-11-11T11:40:00Z' }],
          backups: [{ name: 'b1', phase: 'completed', stoppedAt: '2026-11-11T09:00:00Z' }, { name: 'b0', phase: 'failed', stoppedAt: '2026-11-08T09:00:00Z' }],
          scheduled: [],
          poolers: [],
          declared: [],
          diskNote: 'Disks not measured: you may not list nodes, which the kubelets\' figures need.',
          sources: [],
          commands: [],
        },
      },
    });
    mount('x/cnpg/clusters/db/pg');
    await screen.findByText('Instances');
    expect([...document.querySelectorAll('[data-member] ')].map((e) => e.textContent)).toEqual(['Ppg-1primaryw1—', '2pg-2replica, streamingw1—', '3pg-3replica, streamingw1—']);
    expect([...document.querySelectorAll('[data-tower] [data-plate]')].map((e) => e.getAttribute('data-plate'))).toEqual(['ok', 'ok', 'ok']);
    expect(screen.getByText('WAL archived')).toBeTruthy();
    expect(document.querySelectorAll('[data-member]')).toHaveLength(3);
    expect(document.querySelectorAll('[data-mark="completed"]')).toHaveLength(1);
    expect(document.querySelectorAll('[data-mark="failed"]')).toHaveLength(1);
    const color = (mark: string) => document.querySelector<HTMLElement>(`[data-mark="${mark}"][data-level]`)?.style.background;
    expect([color('completed'), color('failed')]).toEqual(['var(--color-ok)', 'var(--color-bad)']);
    expect(screen.getByText('Failing over from pg-2 to pg-1')).toBeTruthy();
    expect(screen.getByText(/Disks not measured/)).toBeTruthy();
  });
});

describe("a cluster page's instances", () => {
  const GIB = 1024 ** 3;
  const disk = (usedBytes: number, over = {}) => ({ claim: 'c', usedBytes: usedBytes * GIB, capacityBytes: 100 * GIB, trustworthy: true, ...over });
  const page = (members: object[], over: Partial<Summary> = {}, more: object = {}) => {
    stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: { now: NOW, summary: summary('pg', over), members, conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [], ...more },
      },
    });
    mount('x/cnpg/clusters/db/pg');
  };
  const said = (name: string) => document.querySelector(`[data-member="${name}"]`)?.textContent ?? '';

  it('fills each bar by its data disk, and marks a disk that fills, the WAL one too', async () => {
    page([
      { name: 'pg-1', role: 'primary', state: 'healthy', timeline: 1, data: disk(24) },
      { name: 'pg-2', role: 'replica', state: 'healthy', timeline: 1, data: disk(85) },
      { name: 'pg-3', role: 'replica', state: 'healthy', timeline: 1, data: disk(10), wal: disk(95) },
    ]);
    await screen.findByText('pg-3');
    const bar = (name: string) => document.querySelector<HTMLElement>(`[data-member="${name}"] [data-meter] span > span`)?.style.background;
    expect(['pg-1', 'pg-2'].map(bar)).toEqual(['var(--color-ok)', 'var(--color-warn)']);
    await screen.findByText('Instances');
    const drawn = Object.fromEntries([...document.querySelectorAll<HTMLElement>('[data-member]')].map((e) => [e.dataset['member'], [e.querySelector<HTMLElement>('[data-meter]')?.dataset['meter'], e.dataset['level']]]));
    expect(drawn).toEqual({ 'pg-1': ['24', 'ok'], 'pg-2': ['85', 'warn'], 'pg-3': ['10', 'bad'] });
    expect(document.querySelector('[data-member="pg-3"] [data-disk="wal"] [data-mark="bad"]')).not.toBeNull();
    // Drawn from the bottom up: what fills is on the tower too.
    expect([...document.querySelectorAll('[data-tower] [data-plate]')].map((e) => e.getAttribute('data-plate'))).toEqual(['bad', 'warn', 'ok']);
    expect(said('pg-1')).toContain('24%24 GiB / 100 GiB');
    expect(said('pg-3')).toContain('WAL 95 GiB / 100 GiB');
  });

  it("gives no share of a disk that was not measured or whose capacity is not the claim's", async () => {
    page([
      { name: 'pg-1', role: 'primary', state: 'healthy', timeline: 1, data: disk(24) },
      { name: 'pg-2', role: 'replica', state: 'failed', timeline: 1 },
      { name: 'pg-3', role: 'replica', state: 'healthy', timeline: 1, data: disk(10, { trustworthy: false }) },
    ]);
    await screen.findByText('Instances');
    const failed = document.querySelector('[data-member="pg-2"]');
    expect(failed?.querySelector('[data-meter]')?.getAttribute('data-meter')).toBe('unknown');
    expect(failed?.querySelector('[data-mark="bad"]')).not.toBeNull();
    expect(said('pg-2')).toContain('no pod');
    expect(said('pg-2')).toContain('—');
    expect(said('pg-3')).toContain('—10 GiB');
    expect(said('pg-3')).not.toContain('100 GiB');
  });

  it('says a replica left on another timeline, the one being promoted, and a pod whose label disagrees', async () => {
    page(
      [
        { name: 'pg-1', role: 'primary', state: 'healthy', timeline: 4, pod: { phase: 'Running', ready: true, restarts: 2, node: 'w1', roleLabel: 'replica' } },
        { name: 'pg-2', role: 'replica', state: 'healthy', timeline: 4, target: true, pod: { phase: 'Pending', ready: false, restarts: 0 } },
        { name: 'pg-3', role: 'replica', state: 'healthy', timeline: 3 },
      ],
      { timeline: 4, target: 'pg-2', nodesUsed: 1 },
    );
    await screen.findByText('Instances');
    expect(said('pg-1')).toContain('2 restarts · labeled replicaw1');
    expect(said('pg-2')).toContain('not ready · Pending');
    expect(said('pg-2')).toContain('promoting');
    expect(said('pg-3')).toContain('timeline 3');
    expect(said('pg-1')).not.toContain('timeline');
    expect(screen.getByText('one node')).toBeTruthy();
  });

  it('says the phase of a cluster that is not healthy, and keeps the one of a healthy cluster for its tooltip', async () => {
    page([], { health: 'degraded', phase: 'Waiting for the instances to become active' });
    await screen.findByText('Instances');
    expect(document.querySelector('header [data-health="degraded"] [data-mark="bad"]')).not.toBeNull();
    expect(document.querySelector('header')?.textContent).toContain('DegradedWaiting for the instances to become active');
    cleanup();
    page([], { phase: 'Cluster in healthy state' });
    await screen.findByText('Instances');
    expect(document.querySelector('header')?.textContent).not.toContain('Cluster in healthy state');
    expect(document.querySelector('header [data-health="healthy"]')?.getAttribute('title')).toBe('Cluster in healthy state');
  });

  it("gives the reason of a phase, and the cluster's two services", async () => {
    page([], { health: 'degraded', phaseReason: 'pg-2 was evicted' }, { writeService: 'pg-rw', readService: 'pg-r' });
    await screen.findByText('pg-2 was evicted');
    expect(document.querySelector('header')?.textContent).toContain('write pg-rw');
    expect(document.querySelector('header')?.textContent).toContain('read pg-r');
  });

  it('offers no lag to read where one instance is all there is', async () => {
    page([], { expected: 1 });
    await screen.findByText('Instances');
    expect(document.querySelector('[data-lag-read]')).toBeNull();
    cleanup();
    page([], { expected: 2 });
    await screen.findByText('Instances');
    expect(document.querySelector('[data-lag-read]')).not.toBeNull();
  });

  it('draws the primary at the top of the tower, wherever the operator names it', async () => {
    page([], {
      instances: [
        { name: 'pg-2', role: 'replica', state: 'failed' },
        { name: 'pg-1', role: 'primary', state: 'healthy' },
      ],
    });
    await screen.findByText('Instances');
    // Drawn from the bottom up.
    expect([...document.querySelectorAll('[data-tower] [data-plate]')].map((e) => e.getAttribute('data-plate'))).toEqual(['bad', 'ok']);
  });

  it('puts each backup in its own 24 h, several a day together, and counts the older ones', async () => {
    const at = (h: number) => new Date(Date.parse(NOW) - h * 3_600_000).toISOString();
    stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: {
          now: NOW, summary: summary('pg'), members: [], conditions: [], events: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [],
          backups: [
            { name: 'ahead', phase: 'running', startedAt: at(-0.5) },
            { name: 'b1', phase: 'completed', stoppedAt: at(23) },
            { name: 'b2', phase: 'failed', stoppedAt: at(25), error: 'no space left' },
            { name: 'old', phase: 'completed', stoppedAt: at(31 * 24) },
          ],
        },
      },
    });
    mount('x/cnpg/clusters/db/pg');
    const days = await screen.findByRole('list', { name: '3 backups in the last 30 days, 1 older' });
    const slots = [...days.children];
    expect(slots).toHaveLength(30);
    expect([...slots.at(-1)!.querySelectorAll('[data-mark]')].map((e) => e.getAttribute('data-mark'))).toContain('completed');
    expect(slots.at(-1)?.getAttribute('title')).toBe('Last 24 h\nahead: running\nb1: completed');
    expect(slots.at(-2)?.getAttribute('title')).toBe('1 d ago\nb2: failed - no space left');
    expect(slots.at(-3)?.getAttribute('title')).toBe('2 d ago\nno backup');
  });

  it('draws a day of many backups as one plate for each level, a failure among them at the top', async () => {
    const at = (h: number) => new Date(Date.parse(NOW) - h * 3_600_000).toISOString();
    const hourly = Array.from({ length: 48 }, (_, h) => ({ name: `h${String(h)}`, phase: h === 30 ? 'failed' : 'completed', stoppedAt: at(h + 0.5) }));
    const four = Array.from({ length: 4 }, (_, i) => ({ name: `q${String(i)}`, phase: 'completed', stoppedAt: at(49 + i) }));
    stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: { now: NOW, summary: summary('pg'), members: [], conditions: [], events: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [], backups: [...hourly, ...four] },
      },
    });
    mount('x/cnpg/clusters/db/pg');
    const slots = [...(await screen.findByRole('list', { name: '52 backups in the last 30 days' })).children];
    const drawn = (slot: Element | undefined) => [...(slot?.querySelectorAll('[data-share]') ?? [])].map((e) => [e.getAttribute('data-level'), e.getAttribute('data-share')]);
    expect(drawn(slots.at(-1))).toEqual([['ok', '24']]);
    expect(drawn(slots.at(-2))).toEqual([['bad', '1'], ['ok', '23']]);
    // The height is the share, not only what is said of it.
    expect([...(slots.at(-2)?.querySelectorAll<HTMLElement>('[data-share]') ?? [])].map((e) => e.style.flexGrow)).toEqual(['1', '23']);
    expect(slots.at(-2)?.getAttribute('title')).toContain('h30: failed');
    // A few are still a plate each.
    expect(slots.at(-3)?.querySelectorAll('[data-mark="completed"]')).toHaveLength(4);
  });
});

describe("the Postgres tab of an instance's pod", () => {
  it("is its cluster's page, compact, the pod's own instance ringed", async () => {
    const s = summary('pg');
    stub({
      '/x/kind/cnpg/pods/db/pg-2': { body: { pod: 'pg-2', role: 'replica', of: s } },
      '/x/kind/cnpg/clusters/db/pg': {
        body: { now: NOW, summary: s, members: s.instances, conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [] },
      },
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchInterval: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PostgresTab cluster="kind" kind="pods" namespace="db" name="pg-2" />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await screen.findByText('Instances');
    expect([...document.querySelectorAll('[data-member]')].map((e) => e.querySelector('.outline-fg') !== null)).toEqual([false, true, false]);
    expect(document.querySelector('[data-lag-read]')).toBeNull();
  });
});

describe("a cluster page's replication lag", () => {
  const LAG = '/x/kind/cnpg/clusters/db/pg/lag';
  const body = () => {
    const s = summary('pg');
    return { now: NOW, summary: s, members: [], conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [] };
  };
  const open = async (lag: { status?: number; body: unknown }) => {
    const asked = stub({ '/x/kind/cnpg/clusters/db/pg': { body: { ...body(), commands: [] } }, [LAG]: lag });
    mount('x/cnpg/clusters/db/pg');
    const button = await waitFor(() => {
      const found = document.querySelector<HTMLButtonElement>('[data-lag-read]');
      expect(found).not.toBeNull();
      return found!;
    });
    return { asked, button };
  };

  it('reads nothing until the button is pressed, then draws each lag by its standby', async () => {
    const { asked, button } = await open({ body: { primary: 'pg-1', replicas: [{ name: 'pg-2', state: 'streaming', sync: 'async', write: 0.001, flush: 0.004, replay: 0.0124 }, { name: 'pg-3', state: 'streaming', sync: 'async', replay: 12.6 }] } });
    expect(asked).not.toContain(LAG);
    fireEvent.click(button);
    await waitFor(() => expect(document.querySelector('[data-lag-replica="pg-2"]')).not.toBeNull());
    expect(asked.filter((u) => u === LAG)).toHaveLength(1);
    expect(document.querySelector('[data-lag-replica="pg-2"]')?.textContent).toBe('12 msreplay4 msflush1 mswrite');
    // A lag Postgres did not report is a dash, not 0.
    expect(document.querySelector('[data-lag-replica="pg-3"]')?.textContent).toBe('12.6 sreplay—flush—write');
  });

  it.each([
    [403, 'exec_forbidden', 'Refused: no exec on the primary'],
    [403, 'read_only', 'Read-only cluster'],
    [422, 'no_psql', 'No psql in the image'],
    [504, 'exec_timed_out', 'Timed out'],
    [502, 'lag_truncated', 'Answer cut'],
  ])('names a %i %s as its own answer, never as 0 s', async (status, code, label) => {
    const { button } = await open({ status, body: { code, message: 'said' } });
    fireEvent.click(button);
    await waitFor(() => expect(document.querySelector(`[data-lag-problem="${code}"]`)).not.toBeNull());
    expect(screen.getByText(label)).toBeTruthy();
    expect(document.querySelector('[data-lag-replica]')).toBeNull();
  });

  it('says a standby that does not stream, one that is waited for, and one the primary does not list', async () => {
    const members = [
      { name: 'pg-1', role: 'primary', state: 'healthy' },
      { name: 'pg-2', role: 'replica', state: 'healthy' },
      { name: 'pg-3', role: 'replica', state: 'healthy' },
    ];
    stub({
      '/x/kind/cnpg/clusters/db/pg': { body: { ...body(), members, commands: [] } },
      [LAG]: { body: { primary: 'pg-1', replicas: [{ name: 'pg-2', state: 'catchup', sync: 'quorum', replay: 3 }, { name: 'far-1', state: 'streaming', sync: 'async', replay: 0.002 }] } },
    });
    mount('x/cnpg/clusters/db/pg');
    fireEvent.click(await screen.findByText('Read lag'));
    await waitFor(() => expect(document.querySelector('[data-lag-replica="far-1"]')).not.toBeNull());
    const two = document.querySelector('[data-member="pg-2"] [data-lag-replica]');
    expect(two?.textContent).toContain('catchup · quorum');
    expect(two?.querySelector('[data-mark="warn"]')).not.toBeNull();
    expect(document.querySelector('[data-member="pg-3"]')?.textContent).toContain('lag —');
    expect(document.querySelector('[data-member="pg-1"]')?.textContent).not.toContain('lag');
  });

  it('says an empty answer is nobody streaming, not a failure', async () => {
    const { button } = await open({ body: { primary: 'pg-1', replicas: [] } });
    fireEvent.click(button);
    await screen.findByText('no standby streaming');
    expect(document.querySelector('[data-lag-problem]')).toBeNull();
  });
});

describe("a cluster page's commands", () => {
  it('draws the lines to copy and a copy sends no request', async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal('isSecureContext', true);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const s = summary('pg');
    const commands = [
      { act: 'backup', line: 'kubectl cnpg backup pg -n db' },
      { act: 'promote', instance: "x'y", line: `kubectl cnpg promote pg 'x'\\''y' -n db` },
    ];
    const asked = stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: { now: NOW, summary: s, members: [], conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [], commands },
      },
    });
    mount('x/cnpg/clusters/db/pg');
    await screen.findByText('Back up now');
    expect(document.querySelectorAll('[data-command]')).toHaveLength(2);
    const before = asked.length;
    fireEvent.click(document.querySelectorAll('[data-command] button')[1]!);
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(commands[1]!.line));
    expect(asked.length).toBe(before);
    Reflect.deleteProperty(navigator, 'clipboard');
  });

  it('draws the commands last, below the conditions', async () => {
    const s = summary('pg');
    stub({
      '/x/kind/cnpg/clusters/db/pg': {
        body: {
          now: NOW, summary: s, members: [], conditions: [{ type: 'Ready', status: 'True' }], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [],
          commands: [{ act: 'backup', line: 'kubectl cnpg backup pg -n db' }],
        },
      },
    });
    mount('x/cnpg/clusters/db/pg');
    await screen.findByText('Back up now');
    const labels = [...document.querySelectorAll('section[aria-label]')].map((e) => e.getAttribute('aria-label'));
    expect(labels.at(-1)).toBe('Commands');
    expect(labels.indexOf('Conditions')).toBe(labels.length - 2);
    // Nothing at all after it, labelled or not.
    expect(document.querySelector('[data-commands]')?.nextElementSibling).toBeNull();
  });
});

describe("a cluster page's way back", () => {
  const detail = () => {
    const s = summary('pg');
    return {
      now: NOW, summary: s, members: [], conditions: [], events: [], backups: [], scheduled: [], poolers: [], declared: [], sources: [], commands: [],
    };
  };

  it('links to the list when the page was the first opened', async () => {
    stub({ '/x/kind/cnpg/clusters/db/pg': { body: detail() } });
    mount('x/cnpg/clusters/db/pg');
    const back = await waitFor(() => {
      const found = document.querySelector('[data-back]');
      expect(found).not.toBeNull();
      return found;
    });
    expect(back?.getAttribute('href')).toBe('/c/kind/x/cnpg');
  });

  it('is there, once, while the cluster is read and when it cannot be', async () => {
    stub({});
    mount('x/cnpg/clusters/db/pg');
    expect(await screen.findAllByRole('link', { name: 'Back' })).toHaveLength(1);
    await waitFor(() => expect(document.querySelector('[data-cnpg-cluster]')?.getAttribute('aria-busy')).toBe('false'));
    expect(screen.getAllByRole('link', { name: 'Back' })).toHaveLength(1);
  });

  it('keeps the keyboard when the answer comes', async () => {
    stub({ '/x/kind/cnpg/clusters/db/pg': { body: detail() } });
    mount('x/cnpg/clusters/db/pg');
    const back = await screen.findByRole('link', { name: 'Back' });
    expect(document.querySelector('[data-health]')).toBeNull();
    back.focus();
    await waitFor(() => expect(document.querySelector('[data-health]')).not.toBeNull());
    expect(document.activeElement).toBe(back);
    expect(back.isConnected).toBe(true);
  });

  it('grays the drawing beside it over an old answer', async () => {
    const replies: Replies = { '/x/kind/cnpg/clusters/db/pg': { body: detail() } };
    stub(replies);
    mount('x/cnpg/clusters/db/pg');
    await waitFor(() => expect(document.querySelector('header [data-tower]')).not.toBeNull());
    expect(document.querySelector('header [data-old]')).toBeNull();
    replies['/x/kind/cnpg/clusters/db/pg'] = { status: 502, body: {} };
    window.dispatchEvent(new Event('visibilitychange'));
    await waitFor(() => expect(document.querySelector('header [data-old]')).not.toBeNull());
  });

  it('steps back to the list, its filter kept, when the page was opened from it', async () => {
    stub({ [OVERVIEW]: { body: overview([summary('pg')]) }, '/x/kind/cnpg/clusters/db/pg': { body: detail() } });
    const router = mount('x/cnpg?filter=degraded');
    await waitFor(() => expect(router.state.location.pathname).toBe('/c/kind/x/cnpg'));
    await router.navigate('/c/kind/x/cnpg/clusters/db/pg');
    const back = await screen.findByRole('button', { name: 'Back' });
    fireEvent.click(back);
    await waitFor(() => expect(router.state.location.pathname).toBe('/c/kind/x/cnpg'));
    expect(router.state.location.search).toBe('?filter=degraded');
  });
});

describe('the Pods column', () => {
  it('draws each instance pod with its role, and nothing on another kind', async () => {
    const asked = stub({
      '/x/kind/cnpg/pods': { body: { pods: { 'db/pg-1': { role: 'primary', cluster: 'pg' }, 'db/pg-2': { role: 'replica', cluster: 'pg' } }, complete: true } },
    });
    const signal = new AbortController().signal;
    const cells = await roleCells({ cluster: 'kind', kind: 'pods' }, signal);
    expect(cells['db/pg-1']?.text).toBe('primary');
    expect(cells['db/pg-1']?.tone).toBe('ok');
    expect(cells['db/pg-2']?.tone).toBeUndefined();
    expect(cells['db/pg-2']?.href).toBe('/c/kind/x/cnpg/clusters/db/pg');
    await expect(roleCells({ cluster: 'kind', kind: 'services' }, signal)).resolves.toEqual({});
    expect(asked).toEqual(['/x/kind/cnpg/pods']);
  });

  it('draws a table in a page of its own, read as the address names it', async () => {
    const rows = {
      schema: 'public', table: 'orders', verified: true, columnsTotal: 1, more: false, key: 'primary', start: 0,
      columns: [{ name: 'id', type: 'bigint', primary: true }], rows: [[{ text: '7' }]],
    };
    const asked = stub({ '/x/kind/cnpg/clusters/db/pg/tables/public/orders': { body: rows } });
    mount('/w/c/kind/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders');
    await waitFor(() => expect(document.querySelector('[data-table-page="public.orders"] tbody')?.textContent).toBe('7'));
    expect(asked).toContain('/x/kind/cnpg/clusters/db/pg/tables/public/orders');
    expect(document.querySelector('[data-table-page] a')).toBeNull();
    expect(document.querySelector('[data-table-page] [data-pill][title="Beta: tell us what you think"]')?.textContent).toBe('Beta');
  });
});
