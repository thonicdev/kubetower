import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Suspense } from 'react';
import { createMemoryRouter, RouterProvider, type RouteObject } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { CNPG_ANSWERS, EXTRA_CLUSTER, EXTRA_SCENES, REDIS_ANSWERS, REDIS_INSTANCE_ANSWERS } from '../../measure/extras.fixture';
import { certmanager } from './certmanager';
import { cnpg } from './cnpg';
import { dns } from './dns';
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
    ['the Postgres clusters', cnpg.routes, 'x/cnpg', CNPG_ANSWERS, '[data-instance]', false],
    ['one Postgres cluster', cnpg.routes, 'x/cnpg/clusters/shop/orders', CNPG_ANSWERS, '[data-instance]', false],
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
