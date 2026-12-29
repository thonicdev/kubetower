import { test as base, expect, type APIRequestContext, type Page } from '@playwright/test';

import { clusterPath } from '../ui/src/clusters/clusterPath';
import { PASSWORD, sessionFile } from './session';

/**
 * The list's box finds an address or an image (#491), against a real cluster:
 * a pod's address finds that pod and no other, and an image finds the
 * workloads that run it. At a desktop width and at a phone's.
 *
 * It reads the address and the image off one CoreDNS pod's manifest, so it
 * holds on any cluster kubeadm or kind made, and presses nothing that writes.
 */

const CLUSTER = process.env.KT_E2E_CLUSTER ?? '';

const test = base.extend({
  storageState: async ({ storageState }, provide) => {
    await provide(sessionFile() ?? storageState);
  },
});

test.skip(PASSWORD === '', 'KT_E2E_PASSWORD is not set: this path needs a console to sign in to');

/** Every string of a JSON tree, in order: a manifest's tokens, joined. */
function text(value: unknown): string {
  if (typeof value === 'string') return value;
  if (Array.isArray(value)) return value.map(text).join('');
  if (value !== null && typeof value === 'object') return Object.values(value).map(text).join('');
  return '';
}

async function json(request: APIRequestContext, path: string): Promise<unknown> {
  const response = await request.get(path);
  expect(response.ok(), `${path} answered ${String(response.status())}`).toBe(true);
  return response.json();
}

interface Found {
  pod: string;
  address: string;
  image: string;
}

/** A running CoreDNS pod, its address and its image, read through the console. */
async function coreDNS(request: APIRequestContext): Promise<Found | undefined> {
  const cluster = encodeURIComponent(CLUSTER);
  const list = (await json(request, `/api/c/${cluster}/r/pods?namespace=kube-system&search=coredns`)) as {
    data?: { rows?: { name: string }[] };
  };
  for (const { name } of list.data?.rows ?? []) {
    const manifest = text(
      await json(request, `/api/c/${cluster}/manifest?kind=pods&namespace=kube-system&name=${encodeURIComponent(name)}`),
    );
    const address = /\bpodIP:\s*([0-9a-fA-F.:]+)/.exec(manifest)?.[1];
    const image = /\bimage:\s*(\S+)/.exec(manifest)?.[1];
    if (address !== undefined && image !== undefined) return { pod: name, address, image };
  }
  return undefined;
}

async function search(page: Page, kind: string, query: string): Promise<void> {
  await page.goto(`${clusterPath(CLUSTER)}/${kind}`);
  await expect(page.locator('tbody tr').first()).toBeVisible({ timeout: 30_000 });
  // By its name: its hint is shorter on a phone.
  const box = page.getByRole('searchbox', { name: /^Filter / });
  await box.fill(query);
  await expect(page).toHaveURL((url) => url.searchParams.get('search') === query, { timeout: 10_000 });
}

for (const width of [1280, 390]) {
  test(`at ${String(width)}px, an address finds its pod and an image its workloads`, async ({ page }) => {
    test.skip(CLUSTER === '', 'KT_E2E_CLUSTER is not set');
    await page.setViewportSize({ width, height: width > 600 ? 800 : 844 });
    const found = await coreDNS(page.request);
    test.skip(found === undefined, 'no CoreDNS pod with an address on this cluster');
    const { pod, address, image } = found!;

    // The address: that pod's row, and only it - a pod network address is one
    // pod's, and no address it is a prefix of comes along.
    await search(page, 'pods', address);
    const rows = page.locator('tbody tr');
    await expect(rows.filter({ hasText: pod })).toHaveCount(1, { timeout: 30_000 });
    await expect(rows).toHaveCount(1);

    // The image, registry included, which no cell draws: the Deployment that
    // runs it, and its pods.
    await search(page, 'deployments', image);
    await expect(page.locator('tbody tr').filter({ hasText: 'coredns' })).toHaveCount(1, { timeout: 30_000 });
    await search(page, 'pods', image);
    await expect(page.locator('tbody tr').filter({ hasText: pod })).toHaveCount(1, { timeout: 30_000 });
  });
}
