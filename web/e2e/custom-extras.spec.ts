import { spawn } from 'node:child_process';
import { test as base, expect, type APIRequestContext, type Locator, type Page } from '@playwright/test';

import { clusterPath } from '../ui/src/clusters/clusterPath';
import { MUTATION_HEADER, PASSWORD, sessionFile } from './session';

/**
 * A custom extra end to end, against a console whose cluster has a Prometheus
 * it can reach, with the person's own Claude writing every version.
 *
 * Run by `test/custom-extras-e2e.sh`, which starts the console, installs the
 * skill and hands this spec `KT_E2E_CUSTOM_PROPOSE`: the command, a JSON array
 * of its program and arguments, that sends
 * request 1, 2 or 3 to Claude (`claude -p`, `kubetower mcp` as its MCP
 * server). Skipped wherever that is not set, so the smoke job, which has
 * neither a Prometheus nor a Claude, passes it by.
 *
 *   1. A new extra is proposed by Claude; it is reviewed, installed, and its
 *      page draws every view from the cluster's Prometheus.
 *   2. An update adding one view on the same queries: the review shows no
 *      change to what it reads, and it installs as it is.
 *   3. An update adding a query: the review shows the added query before it
 *      installs.
 *      Each update is asked in a new conversation, and keeps every query, kind
 *      and view of the version installed.
 *   4. The extra is removed.
 *
 * `KT_E2E_METRICS_SOURCE`, when set, is the cluster's metrics source, set as
 * Settings sets it before the first step.
 *
 * `KT_E2E_CUSTOM_SHOTS=<dir>` writes a capture of each step at 1280 and 390.
 */

const PROPOSE = process.env.KT_E2E_CUSTOM_PROPOSE ?? '';
const SHOTS = process.env.KT_E2E_CUSTOM_SHOTS ?? '';
/** Past the script's own 540 s limit on `claude -p`. */
const REQUEST_MS = 600_000;
const CLUSTER = process.env.KT_E2E_CLUSTER ?? '';
const SOURCE = process.env.KT_E2E_METRICS_SOURCE ?? '';

const test = base.extend({
  storageState: async ({ storageState }, provide) => {
    await provide(sessionFile() ?? storageState);
  },
});

test.skip(PASSWORD === '', 'KT_E2E_PASSWORD is not set: this path needs a console to sign in to');
test.skip(PROPOSE === '', 'KT_E2E_CUSTOM_PROPOSE is not set: run by test/custom-extras-e2e.sh');
test.describe.configure({ mode: 'serial' });
test.use({ colorScheme: 'dark' });

interface Query {
  id: string;
  query: string;
}
interface Extra {
  id: string;
  name: string;
  version: string;
  sha256: string;
  state: string;
  origin?: string;
  updates?: string;
  update?: { version: string };
  diff?: { addedQueries: Query[]; addedKinds: unknown[]; removedQueries: Query[]; removedKinds: unknown[] };
  manifest?: { queries: Query[]; kinds: { id: string }[]; views: { id: string; widget: string; source: string }[] };
}

/** Everything `before` reads and draws is in `after`, unchanged. */
function keeps(before: Extra, after: Extra): void {
  expect(after.manifest?.queries).toEqual(expect.arrayContaining(before.manifest?.queries ?? []));
  expect(after.manifest?.kinds).toEqual(expect.arrayContaining(before.manifest?.kinds ?? []));
  expect(after.manifest?.views).toEqual(expect.arrayContaining(before.manifest?.views ?? []));
}

/** The views of `after` that `before` does not have. */
function addedViews(before: Extra, after: Extra): string[] {
  const had = new Set((before.manifest?.views ?? []).map((v) => v.id));
  return (after.manifest?.views ?? []).map((v) => v.id).filter((id) => !had.has(id));
}

/** The command, from its JSON array: paths may hold spaces or quotes. */
function proposeCommand(): string[] {
  const parsed: unknown = JSON.parse(PROPOSE);
  if (!Array.isArray(parsed) || parsed.length === 0 || !parsed.every((a) => typeof a === 'string')) {
    throw new Error('KT_E2E_CUSTOM_PROPOSE is not a JSON array of strings');
  }
  return parsed as string[];
}

/** Runs one request in a process group of its own, and on the deadline kills
 *  the whole group, so a request that ran too long cannot propose later. */
async function run(command: string[], step: number): Promise<void> {
  const [program = '', ...args] = command;
  const child = spawn(program, [...args, String(step)], { stdio: 'inherit', detached: true });
  const group = child.pid;
  await new Promise<void>((resolve, reject) => {
    const deadline = setTimeout(() => {
      if (group !== undefined) process.kill(-group, 'SIGKILL');
      reject(new Error(`request ${String(step)} ran past ${String(REQUEST_MS / 1000)} s: killed`));
    }, REQUEST_MS);
    child.on('error', (err) => {
      clearTimeout(deadline);
      reject(err);
    });
    child.on('exit', (code, signal) => {
      clearTimeout(deadline);
      if (code === 0) resolve();
      else reject(new Error(`request ${String(step)} failed: ${String(code ?? signal)}`));
    });
  });
}

/** The one request to Claude for this step, then the proposal it made. */
async function propose(api: APIRequestContext, step: number, before: string | undefined): Promise<Extra> {
  await run(proposeCommand(), step);
  const answer = await api.get('/api/extras/custom');
  expect(answer.status()).toBe(200);
  const { items } = (await answer.json()) as { items: Extra[] };
  const proposals = items.filter((e) => e.state === 'review');
  expect(proposals, 'one proposal to review').toHaveLength(1);
  const proposal = proposals[0] as Extra;
  expect(proposal.origin).toBe('claude');
  if (before !== undefined) expect(proposal.updates).toBe(before);
  return proposal;
}

async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    return doc.scrollWidth - doc.clientWidth;
  });
}

/** The page at 1280 then at 390, with nothing scrolling sideways at either;
 *  `on` is centred at each width. */
async function shot(page: Page, name: string, on?: Locator): Promise<void> {
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.waitForTimeout(300);
    if (on !== undefined) await on.evaluate((el) => el.scrollIntoView({ block: 'center' }));
    expect(await sideways(page), `${name} at ${String(width)}`).toBeLessThanOrEqual(0);
    if (SHOTS !== '') await page.screenshot({ path: `${SHOTS}/${name}-${String(width)}.png`, fullPage: true });
  }
  await page.setViewportSize({ width: 1280, height: 900 });
}

async function settings(page: Page): Promise<void> {
  await page.goto('/settings/extra');
  await page.locator('[data-custom-extras]').waitFor();
}

/** Every view of the installed version drawn from real data: each widget
 *  holding what it draws, none failed, refused or empty. */
async function drawn(page: Page, extra: Extra): Promise<void> {
  await page.goto(`${clusterPath(CLUSTER)}/x/custom/${encodeURIComponent(extra.id)}`);
  const view = page.locator(`[data-custom-page="${extra.id}"]`);
  await view.waitFor();
  const views = extra.manifest?.views ?? [];
  expect(views.length).toBeGreaterThan(0);
  for (const v of views) {
    const box = view.locator(`[data-custom-view="${v.id}"]`);
    const mark = {
      timeseries: '[data-custom-line]',
      value: '[data-custom-value]',
      table: '[data-custom-table] tr',
      objects: '[data-custom-objects] tbody tr',
    }[v.widget];
    expect(mark, `${v.id}: widget ${v.widget}`).toBeDefined();
    await expect(box.locator(mark ?? '-').first(), `${v.id} drawn`).toBeAttached({ timeout: 30_000 });
    await expect(box.locator('[data-custom-view-failed]')).toHaveCount(0);
    await expect(box.locator('[data-custom-view-state]')).toHaveCount(0);
    await expect(box.locator('[data-custom-empty]')).toHaveCount(0);
  }
}

async function review(page: Page, proposal: Extra): Promise<Locator> {
  const card = page.locator(`[data-custom-extra="${proposal.id}"][data-custom-version="${proposal.version}"]`);
  await expect(card.locator('[data-custom-state]')).toHaveAttribute('data-custom-state', 'to review');
  await card.locator('[data-custom-review]').click();
  const dialog = page.locator('[data-custom-review-dialog]');
  await dialog.waitFor();
  return dialog;
}

async function installed(api: APIRequestContext, id: string): Promise<Extra> {
  const { items } = (await (await api.get('/api/extras/custom')).json()) as { items: Extra[] };
  const found = items.filter((e) => e.id === id);
  expect(found, `${id}: one entry, no proposal left`).toHaveLength(1);
  return found[0] as Extra;
}

let current: Extra | undefined;

/** The cluster's metrics source, as Settings sets it, when one is given. */
async function setSource(request: APIRequestContext): Promise<void> {
  if (SOURCE === '') return;
  const answer = await request.put(`/api${clusterPath(CLUSTER)}/metrics/source`, {
    headers: { [MUTATION_HEADER]: '1' },
    data: { source: SOURCE },
  });
  expect(answer.status(), await answer.text()).toBe(200);
}

test('1. a new extra: proposed, reviewed, installed, drawn', async ({ page, request }) => {
  test.setTimeout(900_000);
  await setSource(request);
  const proposal = await propose(request, 1, undefined);
  expect(proposal.updates).toBeUndefined();

  await settings(page);
  await shot(page, '1-proposed', page.locator(`[data-custom-extra="${proposal.id}"]`));

  const dialog = await review(page, proposal);
  await expect(dialog.locator('[data-custom-queries]')).toBeVisible();
  await expect(dialog.locator('[data-custom-diff]')).toHaveCount(0);
  await shot(page, '2-review');
  await shot(page, '2-review-views', dialog.locator('[data-custom-views]'));
  await dialog.locator('[data-custom-install]').click();
  await expect(dialog).toHaveCount(0);

  current = await installed(request, proposal.id);
  expect(current.state).toBe('active');
  expect(current.version).toBe(proposal.version);
  expect(current.origin).toBe('claude');
  await shot(page, '2-installed', page.locator(`[data-custom-extra="${proposal.id}"]`));

  await drawn(page, current);
  await shot(page, '2-dashboard');
});

test('2. an update adding a view: nothing more read, installed as it is', async ({ page, request }) => {
  test.setTimeout(900_000);
  expect(current).toBeDefined();
  const before = current as Extra;
  const proposal = await propose(request, 2, before.version);
  expect(proposal.id).toBe(before.id);
  expect(proposal.diff?.addedQueries ?? []).toEqual([]);
  expect(proposal.diff?.addedKinds ?? []).toEqual([]);
  keeps(before, proposal);
  expect(proposal.manifest?.views.length).toBe((before.manifest?.views.length ?? 0) + 1);

  await settings(page);
  await shot(page, '3-proposed', page.locator(`[data-custom-extra="${proposal.id}"][data-custom-version="${proposal.version}"]`));
  const dialog = await review(page, proposal);
  await expect(dialog.locator('[data-custom-diff]')).toHaveCount(0);
  await shot(page, '3-review');
  await shot(page, '3-review-views', dialog.locator('[data-custom-views]'));
  await dialog.locator('[data-custom-install]').click();
  await expect(dialog).toHaveCount(0);

  current = await installed(request, proposal.id);
  expect(current.state).toBe('active');
  expect(current.version).toBe(proposal.version);
  expect(current.update).toBeUndefined();
  await drawn(page, current);
  await shot(page, '3-dashboard');
  const [view = ''] = addedViews(before, current);
  expect(addedViews(before, current)).toHaveLength(1);
  await shot(page, '3-dashboard-added', page.locator(`[data-custom-view="${view}"]`));
});

test('3. an update adding a query: its difference shown, then installed', async ({ page, request }) => {
  test.setTimeout(900_000);
  expect(current).toBeDefined();
  const before = current as Extra;
  const proposal = await propose(request, 3, before.version);
  expect(proposal.id).toBe(before.id);
  keeps(before, proposal);
  const added = proposal.diff?.addedQueries ?? [];
  expect(added.length).toBeGreaterThan(0);

  await settings(page);
  await shot(page, '4-proposed', page.locator(`[data-custom-extra="${proposal.id}"][data-custom-version="${proposal.version}"]`));
  const dialog = await review(page, proposal);
  const rows = dialog.locator('[data-custom-diff-row="added"]');
  await expect(rows).toHaveCount(added.length);
  for (const q of added) await expect(dialog.locator('[data-custom-diff]')).toContainText(q.query);
  await shot(page, '4-review');
  await shot(page, '4-review-views', dialog.locator('[data-custom-views]'));
  await dialog.locator('[data-custom-install]').click();
  await expect(dialog).toHaveCount(0);

  current = await installed(request, proposal.id);
  expect(current.state).toBe('active');
  expect(current.version).toBe(proposal.version);
  await drawn(page, current);
  await shot(page, '4-dashboard');
  const [view = ''] = addedViews(before, current);
  expect(view).not.toBe('');
  await shot(page, '4-dashboard-added', page.locator(`[data-custom-view="${view}"]`));
});

test('4. the extra removed', async ({ page, request }) => {
  expect(current).toBeDefined();
  const extra = current as Extra;
  await settings(page);
  const card = page.locator(`[data-custom-extra="${extra.id}"]`);
  await card.locator('[data-custom-remove]').click();
  const dialog = page.locator('[data-custom-remove-dialog]');
  await dialog.waitFor();
  await shot(page, '5-remove');
  await dialog.locator('[data-custom-confirm-remove]').click();
  await expect(card).toHaveCount(0);
  await shot(page, '5-removed', page.locator('[data-custom-extras]'));

  const { items } = (await (await request.get('/api/extras/custom')).json()) as { items: Extra[] };
  expect(items.filter((e) => e.id === extra.id)).toEqual([]);
  const menu = await page.goto(`${clusterPath(CLUSTER)}/x/custom/${encodeURIComponent(extra.id)}`);
  expect(menu?.status()).toBeLessThan(500);
  await expect(page.locator('[data-custom-page-absent]')).toBeVisible();
});
