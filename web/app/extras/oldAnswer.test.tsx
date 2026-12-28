import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider, type RouteObject } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { CNPG_ANSWERS, EXTRA_CLUSTER, EXTRA_SCENES, KUBECRON_ANSWERS, REDIS_ANSWERS, REDIS_INSTANCE_ANSWERS } from '../../measure/extras.fixture';
import { certmanager } from './certmanager';
import { cnpg } from './cnpg';
import { dns } from './dns';
import { events } from './events';
import { kubecron } from './kubecron';
import { redis } from './redis';
import { storage } from './storage';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/**
 * A read that fails under an answer the page already holds: the answer stays,
 * marked with the time it was read, under the failure. Every page that keeps
 * its last answer and has no notice of its own is here.
 */

const SAID = 'The answer did not come.';

/** Draws the page and hands back the switch that makes every read fail. */
function draw(routes: RouteObject[], at: string, answers: Readonly<Record<string, unknown>>) {
  const reads = { fail: false, code: 'unreachable', status: 502 };
  const json = (body: unknown, status: number) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', (input: RequestInfo | URL) => {
    const url = new URL(input instanceof Request ? input.url : String(input), 'http://kubetower.test');
    if (reads.fail) return json({ code: reads.code, message: SAID, detail: 'dial tcp: timeout' }, reads.status);
    const answer = answers[url.pathname + url.search] ?? answers[url.pathname];
    return answer === undefined ? json({ code: 'absent', message: 'nothing here' }, 404) : json(answer, 200);
  });
  const router = createMemoryRouter([{ path: 'c/:cluster', children: routes }], { initialEntries: [`/c/${EXTRA_CLUSTER}/${at}`] });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, refetchInterval: false } } });
  render(
    <QueryClientProvider client={client}>
      <Suspense>
        <RouterProvider router={router} />
      </Suspense>
    </QueryClientProvider>,
  );
  /** Reads again: on Refresh, or as the page's own interval does. */
  const again = async (button: boolean) => {
    if (button) fireEvent.click(screen.getByRole('button', { name: /^(Refresh|Read again)$/ }));
    else await act(() => client.refetchQueries());
  };
  return { reads, again };
}

const drawn = (selector: string) => waitFor(() => expect(document.querySelector(selector)).not.toBeNull());
const mark = () => document.querySelector('[data-stale]');

const TODAY = new Date().toISOString().slice(0, 10);
const HISTORY = {
  cronJob: { namespace: 'shop', name: 'nightly-export', schedule: '0 2 * * *', suspended: false, verdict: 'ok', activeCount: 0, runs: [] },
  collector: { state: 'ok' },
  daily: { windowDays: 90, observedSince: `${TODAY}T00:00:00Z`, days: [{ day: TODAY, total: 1, succeeded: 1, running: 0, failed: 0 }] },
  runs: { runs: [], nextCursor: '' },
};

describe('a read that fails under an answer already drawn', () => {
  it.each([
    ['the Redis instance', redis.routes, 'x/redis/shop/cart-redis-master/6379', REDIS_INSTANCE_ANSWERS, '[aria-label="This instance"]', true],
    ['the Redis inventory', redis.routes, 'x/redis', REDIS_ANSWERS, '[data-deployment]', false],
    ['the storage', storage.routes, 'x/storage', EXTRA_SCENES['extra-storage'].answers, '[data-claim]', true],
    ['the certificates', certmanager.routes, 'x/certmanager', EXTRA_SCENES['extra-certmanager'].answers, '[data-cert]', true],
    ['one CronJob', kubecron.routes, 'x/kubecron/shop/nightly-export', { [`/x/${EXTRA_CLUSTER}/kubecron/cronjobs/shop/nightly-export`]: HISTORY }, '[data-square]', true],
    ['the Postgres clusters', cnpg.routes, 'x/cnpg', CNPG_ANSWERS, '[data-tower]', false],
    ['one Postgres cluster', cnpg.routes, 'x/cnpg/clusters/shop/orders', CNPG_ANSWERS, '[data-member]', false],
    ['the events', events.routes, 'x/events', EXTRA_SCENES['extra-events'].answers, '[data-workload]', true],
    ['DNS', dns.routes, 'x/dns', EXTRA_SCENES['extra-dns'].answers, '[data-tile="qps"]', false],
  ] as const)('is said on %s, above it, until one succeeds', async (_, routes, at, answers, kept, button) => {
    const { reads, again } = draw(routes, at, answers);
    await drawn(kept);
    expect(mark()).toBeNull();
    reads.fail = true;
    await again(button);
    await drawn('[data-stale]');
    expect(mark()?.textContent).toMatch(/^Old: read at \d\d:\d\d:\d\d/);
    expect(mark()?.textContent).toContain(SAID);
    const row = document.querySelector(kept);
    expect(row).not.toBeNull();
    expect((mark() as Element).compareDocumentPosition(row as Element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    reads.fail = false;
    await again(button);
    await waitFor(() => expect(mark()).toBeNull());
    expect(document.querySelector(kept)).not.toBeNull();
  });

  it.each([
    ['the Postgres clusters', 'x/cnpg'],
    ['one Postgres cluster', 'x/cnpg/clusters/shop/orders'],
  ])('grays %s of an old answer, and draws them in color again', async (_, at) => {
    const { reads, again } = draw(cnpg.routes, at, CNPG_ANSWERS);
    await drawn('[data-tower]');
    expect(document.querySelector('[data-tower][data-old]')).toBeNull();
    reads.fail = true;
    await again(false);
    await drawn('[data-stale]');
    expect(document.querySelectorAll('[data-tower]:not([data-old])')).toHaveLength(0);
    reads.fail = false;
    await again(false);
    await waitFor(() => expect(document.querySelector('[data-tower][data-old]')).toBeNull());
    expect(document.querySelector('[data-tower]')).not.toBeNull();
  });

  const DAY_RUN = { id: 'r1', namespace: 'shop', cronJob: 'sitemap-generator', pod: 'sitemap-generator-1', trigger: 'scheduled', startedAt: `${TODAY}T00:00:00Z`, status: 'succeeded', retryCount: 0, logSizeBytes: 40, durationMs: 5000, exitCode: 0 };
  const CART = `/x/${EXTRA_CLUSTER}/redis/instances/shop/cart-redis-master/6379`;
  const press = (selector: string) => async () => {
    await drawn(selector);
    fireEvent.click(document.querySelector(selector) as Element);
  };

  it("is taken from a Redis deployment's members by the page's own Refresh", async () => {
    const { reads, again } = draw(redis.routes, 'x/redis/shop/cart-redis-master/6379', REDIS_INSTANCE_ANSWERS);
    await drawn('[data-members-bar]');
    reads.fail = true;
    await again(false);
    await drawn('[data-members-bar] [data-stale]');
    reads.fail = false;
    await again(true);
    await waitFor(() => expect(mark()).toBeNull());
    expect(document.querySelector('[data-members-bar] [data-member-door]')).not.toBeNull();
  });

  // The parts of those pages that are read apart, each under its own mark.
  it.each([
    ["Postgres' statistics", cnpg.routes, 'x/cnpg/clusters/shop/orders', CNPG_ANSWERS, press('[data-connect]'), '[data-stats]', '[data-figure]'],
    ["Postgres' replication lag", cnpg.routes, 'x/cnpg/clusters/shop/orders', CNPG_ANSWERS, press('[data-lag-read]'), '[data-lag]', '[data-lag-replica]'],
    ["KubeCron's calendar", kubecron.routes, 'x/kubecron', KUBECRON_ANSWERS, undefined, '[aria-label="Heatmap"]', '[data-square]'],
    [
      "one day of KubeCron's calendar",
      kubecron.routes,
      `x/kubecron?day=${TODAY}`,
      { ...KUBECRON_ANSWERS, [`/x/${EXTRA_CLUSTER}/kubecron/days/${TODAY}`]: { day: TODAY, collector: { state: 'ok' }, runs: [DAY_RUN], partial: [], unread: [] } },
      undefined,
      '[data-log-layout]',
      '[data-run="r1"]',
    ],
    [
      'the members beside a Redis instance',
      redis.routes,
      'x/redis/shop/cart-redis-master/6379',
      REDIS_INSTANCE_ANSWERS,
      undefined,
      '[data-members-bar]',
      '[data-member-door]',
    ],
    [
      'a Redis key',
      redis.routes,
      'x/redis/shop/cart-redis-master/6379',
      { ...REDIS_INSTANCE_ANSWERS, [`${CART}/key`]: { ...(REDIS_INSTANCE_ANSWERS[CART] as object), key: { name: 'session:ab12', type: 'string', ttl: '29m', length: 2, entries: [{ value: 'ab' }] } } },
      async () => {
        await drawn('[data-key="session:ab12"]');
        fireEvent.click(document.querySelector('[data-key="session:ab12"] button') as Element);
      },
      '[data-key-panel]',
      '[data-string]',
    ],
  ] as const)('is said on %s', async (_, routes, at, answers, open, part, kept) => {
    const { reads, again } = draw(routes, at, answers);
    await open?.();
    await drawn(`${part} ${kept}`);
    expect(document.querySelector(`${part} [data-stale]`)).toBeNull();
    reads.fail = true;
    await again(false);
    await drawn(`${part} [data-stale]`);
    expect(document.querySelector(`${part} [data-stale]`)?.textContent).toContain(SAID);
    expect(document.querySelector(`${part} ${kept}`)).not.toBeNull();
    reads.fail = false;
    await again(false);
    await waitFor(() => expect(mark()).toBeNull());
    expect(document.querySelector(`${part} ${kept}`)).not.toBeNull();
  });

  it.each([
    ['unreachable', 502, 'could not open'],
    ['instance_gone', 404, 'not here any more'],
  ])('takes "reachable" from a Redis instance (%s)', async (code, status, word) => {
    const { reads, again } = draw(redis.routes, 'x/redis/shop/cart-redis-master/6379', REDIS_INSTANCE_ANSWERS);
    await screen.findByText('reachable');
    Object.assign(reads, { fail: true, code, status });
    await again(true);
    await screen.findByText(word);
    expect(screen.queryByText('reachable')).toBeNull();
    reads.fail = false;
    await again(true);
    await screen.findByText('reachable');
    expect(screen.queryByText(word)).toBeNull();
  });
});
