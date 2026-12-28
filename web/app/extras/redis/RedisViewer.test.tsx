import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { Deployment } from './data';
import { modules } from './figures';
import { redis } from './index';

afterEach(() => {
  vi.unstubAllGlobals();
});

/**
 * The inventory, mounted the way the console mounts it, with a fetch stub
 * standing in for `extras/redis`. Every body is the shape the Go route writes,
 * and the stub records every address asked for - which is what the claim
 * "the inventory dials nothing until asked" is checked on.
 */

type Replies = Record<string, { status?: number; body: unknown; contentType?: string }>;

function stub(replies: Replies): string[] {
  const asked: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url;
      asked.push(url);
      const reply = replies[url];
      if (reply === undefined) return Promise.resolve(new Response(`no stub for ${url}`, { status: 599 }));
      const body = typeof reply.body === 'string' ? reply.body : JSON.stringify(reply.body);
      return Promise.resolve(
        new Response(body, { status: reply.status ?? 200, headers: { 'Content-Type': reply.contentType ?? 'application/json' } }),
      );
    }),
  );
  return asked;
}

function mount(path: string) {
  const router = createMemoryRouter([{ path: 'c/:cluster', children: redis.routes }], {
    initialEntries: [`/c/docker-desktop/${path}`],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const INVENTORY = '/x/docker-desktop/redis/';

const EXTERNAL_DOOR = { namespace: 'apps', service: 'sessions', host: 'demo.abc123.cache.amazonaws.com', port: 6379, why: 'it is on 6379' };

const door = (namespace: string, service: string, why = 'the port is named redis') => ({
  namespace,
  service,
  port: 6379,
  why,
});

const backend = (key: string, namespace: string, services: string[], over: Record<string, unknown> = {}) => ({
  key,
  pods: [`${key}-0`],
  behind: `${key}-0`,
  ready: 1,
  reachable: true,
  endpointless: false,
  doors: services.map((s) => door(namespace, s)),
  ...over,
});

/** A deployment of one member: the shape of a Redis nothing else folds with. */
const alone = (member: ReturnType<typeof backend>) => ({
  key: `d:${member.key}`,
  name: member.key,
  evidence: [],
  workloads: [],
  members: [{ workloads: [], ...member }],
  health: member.pods.length === 0 ? 'down' : 'healthy',
  ready: member.pods.length,
  total: member.pods.length,
  engine: member.key === 'valkey' ? 'Valkey' : 'Redis',
  engineFrom: 'image',
  version: member.key === 'valkey' ? '8.1' : '7.4',
  image: member.key === 'valkey' ? 'valkey/valkey:8.1.1' : 'redis:7.4.2',
  nodes: member.pods.map((name) => ({ name, state: 'ready' })),
});

type Namespace = { name: string; backends?: ReturnType<typeof backend>[]; deployments?: unknown[] };

/**
 * The inventory the route writes. A namespace given as `backends` is the
 * older shape, before deployments, and is folded here into deployments of one
 * member each, which is what the route answers for Redises nothing groups.
 */
const inventory = (over: Record<string, unknown> = {}) => {
  const body: Record<string, unknown> = {
    scope: '',
    complete: true,
    services: 3,
    members: 2,
    redises: 2,
    namespaces: [
      { name: 'apps', backends: [backend('valkey', 'apps', ['valkey'])] },
      { name: 'cache', backends: [backend('redis', 'cache', ['redis-master', 'redis-headless'])] },
    ],
    ...over,
  };
  body['namespaces'] = (body['namespaces'] as Namespace[]).map((ns) =>
    ns.deployments !== undefined ? ns : { name: ns.name, deployments: (ns.backends ?? []).map(alone) },
  );
  return body;
};


const sel = (namespace: string, service: string, role: string, roleFrom: string) => ({
  ...door(namespace, service, 'the port is named tcp-redis'),
  role,
  roleFrom,
});
const replication = {
  key: 'd:cache-redis',
  name: 'cache-redis',
  evidence: ['workload', 'pods', 'release'],
  release: 'cache',
  chart: 'redis-19.6.4',
  workloads: ['StatefulSet/cache-redis-master', 'StatefulSet/cache-redis-replicas'],
  members: [
    {
      ...backend('master', 'apps', []),
      doors: [sel('apps', 'cache-redis-master', 'primary', 'labels')],
      role: 'primary',
      roleFrom: 'labels',
      workloads: ['StatefulSet/cache-redis-master'],
    },
    {
      ...backend('replicas', 'apps', []),
      pods: ['cache-redis-replicas-0', 'cache-redis-replicas-1'],
      behind: '2 pods: cache-redis-replicas-0, cache-redis-replicas-1',
      ready: 2,
      doors: [sel('apps', 'cache-redis-replicas', 'replica', 'labels')],
      role: 'replica',
      roleFrom: 'labels',
      workloads: ['StatefulSet/cache-redis-replicas'],
    },
    {
      ...backend('headless', 'apps', []),
      doors: [sel('apps', 'cache-redis-headless', 'headless', 'spec')],
      role: 'headless',
      roleFrom: 'spec',
      workloads: [],
    },
    {
      ...backend('sentinels', 'apps', []),
      doors: [{ ...sel('apps', 'cache-redis', 'sentinel', 'port'), port: 26379 }],
      role: 'sentinel',
      roleFrom: 'port',
      sentinel: true,
      workloads: [],
    },
  ],
  health: 'degraded',
  ready: 2,
  total: 3,
  engine: 'Redis',
  engineFrom: 'image',
  version: '7.4',
  image: 'docker.io/bitnami/redis:7.4.2-debian-12-r0',
  primary: 'cache-redis-master-0',
  nodes: [
    { name: 'cache-redis-master-0', role: 'primary', state: 'ready' },
    { name: 'cache-redis-replicas-0', role: 'replica', state: 'ready' },
    { name: 'cache-redis-replicas-1', role: 'replica', state: 'notready' },
  ],
};
const body = (deployments: unknown[]) =>
  inventory({ services: 3, members: 3, redises: deployments.length, namespaces: [{ name: 'apps', deployments }] });

const tileOf = (key: string) => [...document.querySelectorAll('[data-deployment]')].find((t) => t.getAttribute('data-deployment') === key);
const tiles = () => [...document.querySelectorAll('[data-deployment]')].map((t) => t.getAttribute('data-deployment'));
const filter = (f: string) => document.querySelector(f === 'all' ? 'button[data-total]' : `button[data-part="${f}"]`);
const count = (f: string) => filter(f)?.querySelector('.tabular-nums')?.textContent;
const press = (f: string) => fireEvent.click(filter(f) as HTMLButtonElement);
const pressed = (f: string) => filter(f)?.getAttribute('aria-pressed');
const drawn = (key: string) => [...(tileOf(key)?.querySelectorAll('[data-module]') ?? [])].map((m) => m.getAttribute('data-module'));
const facts = (key: string) => [...(tileOf(key)?.querySelectorAll('[data-facts] > span') ?? [])].map((f) => f.textContent);

describe('the inventory: one tile per deployment, read with no tunnel', () => {
  it('draws health, engine and version on arrival, asking the inventory and nothing else', async () => {
    const asked = stub({ [INVENTORY]: { body: inventory() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:valkey', 'd:redis']));
    const valkey = tileOf('d:valkey');
    expect(valkey?.getAttribute('data-health')).toBe('healthy');
    expect(drawn('d:valkey')).toEqual(['ok']);
    // What is fine is said once, for all of them.
    expect(valkey?.querySelector('[data-troubles]')).toBeNull();
    expect(filter('all')?.textContent).toContain('2deployments, all healthy');
    expect(facts('d:valkey')).toEqual(['1/1 ready', 'Valkey 8.1']);
    // No probe on the page, and no request but the inventory's.
    expect(document.querySelector('[data-probe], [data-probe-each]')).toBeNull();
    expect(screen.queryByRole('button', { name: /probe/i })).toBeNull();
    expect(asked).toEqual([INVENTORY]);
    expect(asked.some((u) => u.includes('/instances/') || u.endsWith('/probe'))).toBe(false);
  });

  it('opens the instance page from the whole tile, carrying the scope as `scope`', async () => {
    stub({ ['/x/docker-desktop/redis/?ns=cache']: { body: inventory({ scope: 'cache', redises: 1, services: 2, namespaces: [(inventory()['namespaces'] as Namespace[])[1]] }) } });
    mount('x/redis?ns=cache');
    await waitFor(() => expect(tiles()).toEqual(['d:redis']));
    const open = tileOf('d:redis')?.querySelector('a');
    expect(open?.getAttribute('href')).toBe('/c/docker-desktop/x/redis/cache/redis-master/6379?scope=cache');
    expect(document.querySelector('[data-scope="cache"] a')?.getAttribute('href')).toBe('/c/docker-desktop/x/redis');
  });

  it('draws a primary, its replicas and its Sentinels as one tile: degraded, its modules, its primary', async () => {
    const asked = stub({ [INVENTORY]: { body: body([replication]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    expect(asked).toEqual([INVENTORY]);
    const tile = tileOf('d:cache-redis');
    expect(tile?.querySelector('a')?.getAttribute('href')).toBe('/c/docker-desktop/x/redis/apps/cache-redis-master/6379');
    expect(tile?.getAttribute('data-health')).toBe('degraded');
    expect(tile?.querySelector('[data-troubles] [data-mark="warn"]')).not.toBeNull();
    expect(tile?.querySelector('[data-troubles]')?.textContent).toBe('Degraded · cache-redis-replicas-1 not ready');
    expect(facts('d:cache-redis')).toEqual(['2/3 ready', 'Redis 7.4', 'sentinel', 'primary cache-redis-master-0']);
    // Of a list with one in trouble, nothing is said of all.
    expect(filter('all')?.textContent).toBe('1deployment');
    // The primary at the top, then the worst.
    expect(drawn('d:cache-redis')).toEqual(['ok', 'bad', 'ok']);
  });

  it('draws one Service in front of the same Redis as one tile, not two', async () => {
    stub({ [INVENTORY]: { body: inventory() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(document.querySelectorAll('ul[aria-label="Redis deployments"] > li')).toHaveLength(2);
  });

  it('says not read, not down, when the pods could not be read, and names the chart when no image said the engine', async () => {
    const unread = {
      ...replication,
      health: 'unknown',
      ready: 0,
      engineFrom: 'chart',
      version: undefined,
      image: undefined,
      nodes: replication.nodes.map((n) => ({ ...n, state: 'unknown' })),
    };
    stub({ [INVENTORY]: { body: body([unread]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    const tile = tileOf('d:cache-redis');
    expect(tile?.getAttribute('data-health')).toBe('unknown');
    expect(tile?.querySelector('[data-troubles]')?.textContent).toBe('Not read');
    expect(filter('down')).toBeNull();
    expect(count('unknown')).toBe('1');
    // A failed read is not zero ready: how many pods, and no count of those ready.
    expect(facts('d:cache-redis').slice(0, 2)).toEqual(['3 pods', 'Redis']);
    expect(tile?.textContent).not.toContain('ready');
    expect(drawn('d:cache-redis')).toEqual(['unknown', 'unknown', 'unknown']);
  });

  it('says how many pods, not how many are ready, when one of them could not be read', async () => {
    const nodes = replication.nodes.map((n, i) => ({ ...n, state: i === 1 ? 'unknown' : 'ready' }));
    stub({ [INVENTORY]: { body: body([{ ...replication, nodes }]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    expect(facts('d:cache-redis')[0]).toBe('3 pods');
    expect(tileOf('d:cache-redis')?.querySelector('[data-facts]')?.textContent).not.toContain('ready');
    // The one not read is an outline, never green.
    expect(drawn('d:cache-redis')).toEqual(['ok', 'unknown', 'ok']);
    expect(tileOf('d:cache-redis')?.querySelector('a')?.title).toContain('cache-redis-replicas-0: not read');
  });

  it('names no primary where there is one pod, and on hover what said the engine', async () => {
    const one = { ...replication, health: 'healthy', ready: 1, total: 1, engineFrom: 'chart', nodes: replication.nodes.slice(0, 1) };
    stub({ [INVENTORY]: { body: body([one, alone(backend('valkey', 'apps', ['valkey']))]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(tileOf('d:cache-redis')?.querySelector('[data-facts]')?.textContent).not.toContain('primary');
    const said = (key: string) => [...(tileOf(key)?.querySelectorAll<HTMLElement>('[data-facts] [title]') ?? [])].map((f) => f.title);
    expect(said('d:cache-redis')).toEqual(['Chart redis-19.6.4']);
    expect(said('d:valkey')).toEqual(['valkey/valkey:8.1.1']);
  });

  it('draws a deployment with nothing behind it as down, first, with no link and no pod drawn', async () => {
    stub({
      [INVENTORY]: {
        body: inventory({
          namespaces: [
            {
              name: 'cache',
              backends: [backend('a', 'cache', ['a']), backend('b', 'cache', ['b'], { pods: [], reachable: false, endpointless: true, behind: 'nothing is behind this Service' })],
            },
          ],
        }),
      },
    });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:b', 'd:a']));
    const b = tileOf('d:b');
    expect(b?.getAttribute('data-health')).toBe('down');
    expect(b?.querySelector('[data-troubles] [data-mark="bad"]')).not.toBeNull();
    expect(b?.querySelector('[data-troubles]')?.textContent).toBe('Down · no pod');
    expect(b?.querySelector('a')).toBeNull();
    expect(drawn('d:b')).toEqual(['unknown']);
    expect(b?.textContent).not.toContain('0/0');
    expect(count('down')).toBe('1');
  });

  it('draws none found, refused, could not list, narrowed and the list as different things', async () => {
    stub({ [INVENTORY]: { body: inventory({ services: 0, redises: 0, namespaces: [] }) } });
    mount('x/redis');
    const empty = await screen.findByText('No Redis.');
    expect(empty.closest('[data-state]')?.getAttribute('data-state')).toBe('empty');
    expect(filter('all')?.textContent).toBe('0deployments');
    cleanup();

    stub({ [INVENTORY]: { status: 403, body: { code: 'list_refused', kind: 'refusal', message: 'You may not list Services on this cluster.' } } });
    mount('x/redis');
    const refused = await screen.findByText('You may not list Services on this cluster.');
    expect(refused.closest('[data-problem]')?.getAttribute('data-kind')).toBe('refusal');
    expect(screen.queryByText('No Redis.')).toBeNull();
    expect(filter('all')).toBeNull();
    cleanup();

    stub({
      [INVENTORY]: {
        status: 502,
        body: { code: 'list_failed', kind: 'failure', message: 'The Services could not be read, so whether this cluster runs a Redis is unknown.' },
      },
    });
    mount('x/redis');
    const failed = await screen.findByText(/whether this cluster runs a Redis is unknown/);
    expect(failed.closest('[data-problem]')?.getAttribute('data-kind')).toBe('failure');
    cleanup();

    // A namespace this person may not list is said, and the counts are floors.
    stub({ [INVENTORY]: { body: inventory({ complete: false, note: 'the Services in payments could not be listed (forbidden)' }) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(document.querySelector('[data-notes]')?.textContent).toContain('Incomplete list: the Services in payments could not be listed (forbidden)');
    expect(filter('all')?.textContent).toContain('≥ 2');
    // Of a list cut short, nothing is said of all.
    expect(filter('all')?.textContent).not.toContain('healthy');
    cleanup();

    stub({ [INVENTORY]: { body: '', status: 404, contentType: 'text/plain' } });
    mount('x/redis');
    expect(await screen.findByText(/not enabled for this cluster/)).toBeTruthy();
  });

  it("shows the gate's own sentence, not the Settings switch, when the gate said why", async () => {
    stub({
      [INVENTORY]: {
        status: 404,
        contentType: 'text/plain; charset=utf-8',
        body:
          'Redis viewer is not enabled on this KubeTower: it is turned off by KT_EXTRAS=-redis ' +
          'in the environment, which the console cannot change while it runs. ' +
          'Change KT_EXTRAS where the deployment sets it and restart KubeTower.\n',
      },
    });
    mount('x/redis');
    expect(await screen.findByText(/which the console cannot change while it runs/)).toBeTruthy();
    expect(screen.queryByText(/Turn it on in Settings/)).toBeNull();
  });

  it("draws the gate's unknown cluster as not here, with its sentence and no retry", async () => {
    const sentence = 'There is no cluster called "docker-desktop" in the kubeconfig this KubeTower reads.';
    stub({
      [INVENTORY]: {
        status: 404,
        contentType: 'application/problem+json',
        body: { type: 'about:blank', title: 'Not found', status: 404, code: 'not_found', detail: sentence },
      },
    });
    mount('x/redis');
    const notice = (await screen.findByText(sentence)).closest('[data-problem]');
    expect(notice?.getAttribute('data-problem')).toBe('unknown_cluster');
    expect(notice?.getAttribute('data-kind')).toBe('absent');
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull();
  });

  it('lists an ExternalName Service to a managed Redis apart, opening its Service', async () => {
    const asked = stub({
      [INVENTORY]: { body: inventory({ services: 0, members: 0, redises: 0, namespaces: [], external: [EXTERNAL_DOOR] }) },
    });
    mount('x/redis');
    await waitFor(() => expect(document.querySelector('[data-external="apps/sessions"]')).not.toBeNull());
    const tile = document.querySelector('[data-external="apps/sessions"]');
    expect(tile?.querySelector('a')?.getAttribute('href')).toBe('/c/docker-desktop/services/apps/sessions?tab=x.redis.backend');
    expect(tile?.querySelector('[data-tile-detail]')?.textContent).toBe('apps · demo.abc123.cache.amazonaws.com:6379');
    expect(document.querySelector('[data-state="empty"]')).toBeNull();
    expect(asked).toEqual([INVENTORY]);
  });
});

describe('the filters', () => {
  const rows = () =>
    body([
      replication,
      alone(backend('valkey', 'apps', ['valkey'])),
      alone(backend('gone', 'apps', ['gone'], { pods: [], reachable: false, endpointless: true, behind: 'nothing' })),
    ]);

  it('count each health and engine, and each narrows the list to exactly its tiles', async () => {
    stub({ [INVENTORY]: { body: rows() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(3));
    expect(['all', 'degraded', 'down', 'redis', 'valkey'].map(count)).toEqual(['3', '1', '1', '2', '1']);
    // No pod unread: nothing to filter on.
    expect(filter('unknown')).toBeNull();

    press('degraded');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    expect(pressed('degraded')).toBe('true');
    press('valkey');
    await waitFor(() => expect(tiles()).toEqual(['d:valkey']));
    // The same tile again goes back to every deployment.
    press('valkey');
    await waitFor(() => expect(tiles()).toHaveLength(3));
  });

  it('counts an engine only for an engine present, unless it is the one picked', async () => {
    stub({ [INVENTORY]: { body: body([replication]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(1));
    expect(count('redis')).toBe('1');
    expect(filter('valkey')).toBeNull();
    cleanup();
    stub({ [INVENTORY]: { body: body([replication]) } });
    mount('x/redis?show=valkey');
    expect(await screen.findByText('No match.')).toBeTruthy();
    expect(pressed('valkey')).toBe('true');
  });

  it('reads the filter from the address, says no match, and hides the external tiles under a filter', async () => {
    stub({ [INVENTORY]: { body: inventory({ external: [EXTERNAL_DOOR] }) } });
    mount('x/redis?show=down');
    expect(await screen.findByText('No match.')).toBeTruthy();
    expect(pressed('down')).toBe('true');
    expect(document.querySelector('[data-external]')).toBeNull();
    cleanup();
    stub({ [INVENTORY]: { body: inventory({ external: [EXTERNAL_DOOR] }) } });
    mount('x/redis?show=nonsense');
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(pressed('all')).toBe('true');
    expect(document.querySelector('[data-external]')).not.toBeNull();
  });
});

describe('a deployment in trouble', () => {
  it('has its primary at the top, wherever the answer lists it', () => {
    const nodes = [
      { name: 'p-0', role: 'replica' as const, state: 'notready' as const },
      { name: 'p-1', role: 'replica' as const, state: 'notready' as const },
      { name: 'p-2', role: 'primary' as const, state: 'ready' as const },
    ];
    expect(modules({ health: 'degraded', nodes } as unknown as Deployment)).toEqual(['ok', 'bad', 'bad']);
  });

  it('is never drawn all in green, and draws and names no more than fits', async () => {
    const nodes = (n: number, state: string) => Array.from({ length: n }, (_, i) => ({ name: `p-${String(i)}`, role: i === 0 ? 'primary' : 'replica', state }));
    const odd = { ...replication, key: 'd:odd', name: 'odd', ready: 3, nodes: nodes(3, 'ready') };
    const three = { ...replication, key: 'd:three', name: 'three', health: 'down', ready: 0, nodes: nodes(3, 'notready') };
    const huge = { ...replication, key: 'd:huge', name: 'huge', health: 'down', ready: 0, total: 500, nodes: nodes(500, 'notready') };
    stub({ [INVENTORY]: { body: body([odd, three, huge]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:three', 'd:huge', 'd:odd']));
    expect(drawn('d:odd')).toEqual(['unknown', 'unknown', 'unknown']);
    expect(tileOf('d:odd')?.querySelector('[data-troubles]')?.textContent).toBe('Degraded');
    // Three are named: "and 1 more" would take as much room.
    expect(tileOf('d:three')?.querySelector('[data-troubles]')?.textContent).toBe('Down · p-0, p-1, p-2 not ready');
    expect(drawn('d:huge')).toEqual(['bad', 'bad', 'bad']);
    expect(tileOf('d:huge')?.querySelector('[data-troubles]')?.textContent).toBe('Down · p-0, p-1 and 498 more not ready');
    expect(facts('d:huge')[0]).toBe('0/500 ready');
    expect((tileOf('d:huge')?.querySelector('a')?.title ?? '').split('\n').length).toBeLessThan(15);
  });

  it('keeps the last answer in gray when the next one fails', async () => {
    let fails = false;
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(fails ? new Response('{"code":"list_failed","kind":"failure","message":"No answer."}', { status: 502, headers: { 'Content-Type': 'application/json' } }) : new Response(JSON.stringify(inventory()), { headers: { 'Content-Type': 'application/json' } }))));
    const router = createMemoryRouter([{ path: 'c/:cluster', children: redis.routes }], { initialEntries: ['/c/docker-desktop/x/redis'] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(document.querySelector('[data-modules].grayscale')).toBeNull();
    expect(document.querySelector('[data-redis-page] [data-stale]')).toBeNull();
    fails = true;
    await act(() => client.refetchQueries());
    await waitFor(() => expect(document.querySelectorAll('[data-modules].grayscale')).toHaveLength(2));
    expect(tiles()).toHaveLength(2);
    // And says so, once, above them.
    expect(document.querySelectorAll('[data-redis-page] [data-stale]')).toHaveLength(1);
  });
});

describe('what the inventory could not read', () => {
  it('says which namespaces were grouped without their pods', async () => {
    stub({
      [INVENTORY]: {
        body: {
          ...body([replication]),
          podsNotes: ['pods in apps not read: forbidden'],
        },
      },
    });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    expect(document.querySelector('[data-notes]')?.textContent).toBe('Pods in apps not read: forbidden');
  });
});
