import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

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
const filter = (f: string) => document.querySelector(`[data-filter="${f}"]`);
const count = (f: string) => filter(f)?.getAttribute('data-count');
const press = (f: string) => fireEvent.click(filter(f)?.querySelector('button') as HTMLButtonElement);
const pressed = (f: string) => filter(f)?.querySelector('button')?.getAttribute('aria-pressed');

describe('the inventory: one tile per deployment, read with no tunnel', () => {
  it('draws health, engine and version on arrival, asking the inventory and nothing else', async () => {
    const asked = stub({ [INVENTORY]: { body: inventory() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:valkey', 'd:redis']));
    const valkey = tileOf('d:valkey');
    expect(valkey?.getAttribute('data-health')).toBe('healthy');
    expect(valkey?.getAttribute('data-tone')).toBe('ok');
    expect(valkey?.textContent).toContain('Healthy');
    expect(valkey?.textContent).toContain('Valkey 8.1');
    expect(valkey?.querySelector('[data-ring]')?.getAttribute('aria-label')).toBe('1 of 1 instances ready');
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
    const open = tileOf('d:redis')?.querySelector('[data-tile-open]');
    expect(open?.getAttribute('href')).toBe('/c/docker-desktop/x/redis/cache/redis-master/6379?scope=cache');
    expect(open?.textContent).toBe('redis');
  });

  it('draws a primary, its replicas and its Sentinels as one tile: degraded, its ring and its topology', async () => {
    const asked = stub({ [INVENTORY]: { body: body([replication]) } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toEqual(['d:cache-redis']));
    expect(asked).toEqual([INVENTORY]);
    const tile = tileOf('d:cache-redis');
    expect(tile?.querySelector('[data-tile-open]')?.getAttribute('href')).toBe('/c/docker-desktop/x/redis/apps/cache-redis-master/6379');
    expect(tile?.getAttribute('data-health')).toBe('degraded');
    expect(tile?.getAttribute('data-tone')).toBe('warn');
    expect(tile?.querySelector('[data-tile-detail]')?.textContent).toBe('apps · primary cache-redis-master-0');
    expect(tile?.textContent).toContain('Redis 7.4');
    expect(tile?.textContent).toContain('sentinel');
    expect(tile?.querySelector('[data-ring]')?.getAttribute('aria-label')).toBe('2 of 3 instances ready');
    const topology = screen.getByRole('img', { name: /^Topology: / });
    expect(topology.getAttribute('aria-label')).toBe('Topology: primary, ready; replica, ready; replica, not ready');
    expect(topology.querySelector('[data-instance="cache-redis-master-0"]')?.getAttribute('data-role')).toBe('primary');
  });

  it('draws one Service in front of the same Redis as one tile, not two', async () => {
    stub({ [INVENTORY]: { body: inventory() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(2));
    expect(document.querySelectorAll('[data-tile-grid="regular"] > li')).toHaveLength(2);
  });

  it('says unknown, not down, when the pods could not be read, and names the chart when no image said the engine', async () => {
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
    expect(tile?.getAttribute('data-tone')).toBe('none');
    expect(tile?.textContent).toContain('Unknown');
    expect([...(tile?.querySelectorAll('[data-pill]') ?? [])].map((p) => p.textContent)).toContain('Redis');
    expect(count('down')).toBe('0');
    expect(count('unknown')).toBe('1');
    // A failed read is not zero ready: no ring, and the discs say not read.
    expect(tile?.querySelector('[data-ring]')).toBeNull();
    expect(screen.queryByLabelText(/instances ready/)).toBeNull();
    expect(screen.getByRole('img', { name: /^Topology: / }).getAttribute('aria-label')).toBe('Topology: primary, not read; replica, not read; replica, not read');
  });

  it('draws a deployment with nothing behind it as down, with no link and no ring', async () => {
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
    await waitFor(() => expect(tiles()).toEqual(['d:a', 'd:b']));
    const b = tileOf('d:b');
    expect(b?.getAttribute('data-health')).toBe('down');
    expect(b?.getAttribute('data-tone')).toBe('bad');
    expect(b?.querySelector('a')).toBeNull();
    expect(b?.querySelector('[data-ring]')).toBeNull();
    expect(count('down')).toBe('1');
  });

  it('draws none found, refused, could not list, narrowed and the list as different things', async () => {
    stub({ [INVENTORY]: { body: inventory({ services: 0, redises: 0, namespaces: [] }) } });
    mount('x/redis');
    const empty = await screen.findByText('No Redis.');
    expect(empty.closest('[data-state]')?.getAttribute('data-state')).toBe('empty');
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
    // A floor of nothing is still a floor.
    expect(filter('degraded')?.textContent).toContain('≥ 0');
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

describe('the filter tiles', () => {
  const rows = () =>
    body([
      replication,
      alone(backend('valkey', 'apps', ['valkey'])),
      alone(backend('gone', 'apps', ['gone'], { pods: [], reachable: false, endpointless: true, behind: 'nothing' })),
    ]);

  it('count each health and engine, and each narrows the grid to exactly its tiles', async () => {
    stub({ [INVENTORY]: { body: rows() } });
    mount('x/redis');
    await waitFor(() => expect(tiles()).toHaveLength(3));
    expect(['all', 'degraded', 'down', 'redis', 'valkey'].map(count)).toEqual(['3', '1', '1', '2', '1']);
    // No pod unread: no Unknown tile.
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

  it('draws an engine tile only for an engine present, unless it is the one picked', async () => {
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
