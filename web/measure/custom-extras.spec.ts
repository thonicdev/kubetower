import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* -------------------------------------------------------------------------- */
/* Custom extras (#496)                                                       */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=custom-extras`, at 1280 and 390 in the dark theme: Settings › Extra
 * › Custom with one active extra and one proposal; the proposal reviewed and
 * installed, its page drawn, then turned off and removed. Nothing scrolls
 * sideways at either width. `CUSTOM_EXTRAS_SHOTS=<dir>` writes the captures.
 */

test.use({ colorScheme: 'dark' });

const SHOTS = process.env['CUSTOM_EXTRAS_SHOTS'];

async function shot(page: Page, name: string): Promise<void> {
  if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
}

/** No text in the section but labels, values and states: no paragraph longer
 *  than one short line. */
async function noProse(page: Page, selector: string): Promise<void> {
  const long = await page.locator(`${selector} p`).evaluateAll((all) =>
    all.map((p) => p.textContent ?? '').filter((text) => text.split(/\s+/).length > 6),
  );
  expect(long).toEqual([]);
}

for (const width of [1280, 390]) {
  const w = String(width);

  test(`a proposal reviewed, installed, drawn, disabled and removed at ${w}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras');
    const section = page.locator('[data-custom-extras]');
    await section.waitFor();
    await section.scrollIntoViewIfNeeded();

    const proposal = page.locator('[data-custom-extra="node-pressure"]');
    await expect(proposal.locator('[data-custom-state]')).toHaveAttribute('data-custom-state', 'to review');
    await expect(page.locator('[data-custom-extra="api-latency"] [data-custom-state]')).toHaveAttribute('data-custom-state', 'active');
    await noProse(page, '[data-custom-extras]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    // Where it came from and when are in its About.
    await proposal.locator('[data-extra-about]').click();
    const about = page.locator('[data-custom-about="node-pressure"]');
    await expect(about.locator('[data-custom-origin]')).toHaveText('Claude');
    await expect(about.locator('[data-custom-proposed]')).toHaveText(/^2026-12-14$/);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await page.keyboard.press('Escape');
    await expect(about).toHaveCount(0);
    await shot(page, `${w}-custom-section-v2`);

    // Review, then install exactly what was reviewed.
    await proposal.locator('[data-custom-review]').click();
    const review = page.locator('[data-custom-review-dialog]');
    await expect(review.locator('[data-custom-queries]')).toContainText('node_cpu_seconds_total');
    await expect(review.locator('[data-custom-kinds]')).toContainText('v1 nodes');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-review`);
    await review.locator('[data-custom-install]').click();
    await expect(review).toHaveCount(0);
    await expect(proposal.locator('[data-custom-state]')).toHaveAttribute('data-custom-state', 'active');
    await shot(page, `${w}-custom-installed`);

    // Drawn on its own page.
    await proposal.locator('[data-custom-open]').click();
    const drawn = page.locator('[data-custom-page="node-pressure"]');
    await drawn.waitFor();
    await expect(drawn.locator('[data-custom-view="cpu"] [data-custom-line]')).toHaveCount(3);
    await expect(drawn.locator('[data-custom-view="mem"] [data-custom-value]')).toHaveText(/0\.683/);
    await expect(drawn.locator('[data-custom-view="load"] [data-custom-table] tr')).toHaveCount(3);
    await expect(drawn.locator('[data-custom-view="nodes"] [data-custom-objects] tbody tr')).toHaveCount(3);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-page`);

    // Back to Settings: off, then removed.
    await page.getByRole('link', { name: 'Settings', exact: true }).first().click();
    await page.locator('a[href^="/settings/extra"]').first().click();
    await section.waitFor();
    const installed = page.locator('[data-custom-extra="node-pressure"]');
    await installed.locator('[role="switch"]').click();
    await expect(installed.locator('[data-custom-state]')).toHaveAttribute('data-custom-state', 'disabled');
    await installed.scrollIntoViewIfNeeded();
    await shot(page, `${w}-custom-disabled`);
    // On a phone Remove is in About.
    if (width < 640) {
      await expect(installed.locator('[data-custom-remove]')).toBeHidden();
      await installed.locator('[data-extra-about]').click();
      await page.locator('[data-custom-about-remove]').click();
    } else {
      await installed.locator('[data-custom-remove]').click();
    }
    const remove = page.locator('[data-custom-remove-dialog]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-remove`);
    await remove.locator('[data-custom-confirm-remove]').click();
    await expect(page.locator('[data-custom-extra="node-pressure"]')).toHaveCount(0);
    await expect(page.locator('[data-custom-count]')).toHaveText('1/1 active');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  });

  test(`a page whose list cannot be read, and a list narrowed to nothing, at ${w}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras-failed');
    const failed = page.locator('[data-custom-page-failed]');
    await failed.waitFor();
    await expect(page.locator('[data-custom-page-absent]')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-page-failed-v2`);

    await page.goto('/?scene=custom-extras-narrowed');
    const nodes = page.locator('[data-custom-page="node-pressure"] [data-custom-view="nodes"]');
    await nodes.locator('[data-custom-cut]').waitFor();
    await expect(nodes.locator('[data-custom-empty]')).toHaveCount(0);

    // Two views answered in part: the word is visible, and a press opens the
    // warnings.
    const cpu = page.locator('[data-custom-view="cpu"]');
    const load = page.locator('[data-custom-view="load"]');
    await expect(cpu.locator('[data-custom-chart]')).toBeVisible();
    await expect(load.locator('[data-custom-empty]')).toHaveCount(0);
    for (const view of [cpu, load]) {
      await expect(view.locator('summary').getByText('Partial', { exact: true })).toBeVisible();
      await expect(view.locator('li').first()).toBeHidden();
      await view.locator('summary').click();
      await expect(view.getByText('did not answer within 10s')).toBeVisible();
    }
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-page-narrowed-v2`);
  });

  test(`a page drawn whose list then cannot be read again, at ${w}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras-failed-later');
    const drawn = page.locator('[data-custom-page="api-latency"]');
    await drawn.waitFor();
    await expect(page.locator('[data-custom-page-stale]')).toHaveCount(0);
    // Past the read's stale time, coming back to the window reads it again.
    await page.waitForTimeout(5_500);
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange', { bubbles: true })));
    await expect(page.locator('[data-custom-page-stale]')).toHaveText('Not refreshed');
    await expect(drawn).toBeVisible();
    await expect(page.locator('[data-custom-page-failed]')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-custom-page-not-refreshed`);
  });
}

/* -------------------------------------------------------------------------- */
/* An update's added and dropped views, a label-less series (#535)            */
/* -------------------------------------------------------------------------- */

for (const width of [1280, 390]) {
  const w = String(width);

  test(`an update's views marked in its review, and a label-less row named, at ${w}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras-updates');
    const section = page.locator('[data-custom-extras]');
    await section.waitFor();

    // 1.3.0 over 1.2.0 adds the errors view and renames p99: each marked.
    const latency = page.locator('[data-custom-extra="api-latency"][data-custom-version="1.3.0"]');
    await latency.scrollIntoViewIfNeeded();
    await latency.locator('[data-custom-review]').click();
    const review = page.locator('[data-custom-review-dialog]');
    await expect(review.locator('[data-custom-view-mark]')).toHaveCount(2);
    await expect(review.locator('[data-custom-view-row="errors"]')).toHaveAttribute('data-custom-view-mark', 'added');
    await expect(review.locator('[data-custom-view-row="errors"] [data-pill="info"]')).toHaveText('added');
    await expect(review.locator('[data-custom-view-row="p99"]')).toHaveAttribute('data-custom-view-mark', 'changed');
    await expect(review.locator('[data-custom-view-row="p99"] [data-pill="normal"]')).toHaveAttribute('title', 'title');
    await expect(review.locator('[data-custom-diff-row]')).toHaveCount(1);
    await noProse(page, '[data-custom-review-dialog]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-review-added-changed-view-v2`);
    await page.keyboard.press('Escape');
    await expect(review).toHaveCount(0);

    // 0.2.0 over 0.1.0 drops the load view: drawn, marked removed.
    const pressure = page.locator('[data-custom-extra="node-pressure"][data-custom-version="0.2.0"]');
    await pressure.scrollIntoViewIfNeeded();
    await pressure.locator('[data-custom-review]').click();
    await expect(review.locator('[data-custom-view-mark]')).toHaveCount(1);
    await expect(review.locator('[data-custom-view-row="load"]')).toHaveAttribute('data-custom-view-mark', 'removed');
    await expect(review.locator('[data-custom-view-row="load"] [data-pill="muted"]').first()).toHaveText('removed');
    await expect(review.locator('[data-custom-view-row]')).toHaveCount(4);
    await noProse(page, '[data-custom-review-dialog]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-review-removed-view-v2`);
    await page.keyboard.press('Escape');
    await expect(review).toHaveCount(0);

    // 0.2.0 over a 0.1.0 whose file changed on disk: as Changes lists every
    // query, every view is marked added.
    const dns = page.locator('[data-custom-extra="dns-errors"][data-custom-version="0.2.0"]');
    await expect(page.locator('[data-custom-extra="dns-errors"][data-custom-version="0.1.0"] [data-custom-state]')).toHaveAttribute(
      'data-custom-state',
      'modified',
    );
    await dns.scrollIntoViewIfNeeded();
    await dns.locator('[data-custom-review]').click();
    await expect(review.locator('[data-custom-diff-row="added"]')).toHaveCount(2);
    await expect(review.locator('[data-custom-view-mark="added"]')).toHaveCount(2);
    await expect(review.locator('[data-custom-view-row]')).toHaveCount(2);
    await noProse(page, '[data-custom-review-dialog]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-review-installed-unknown-v2`);
    await page.keyboard.press('Escape');
    await expect(review).toHaveCount(0);

    // 1.3.0 installed: its new table's one series, with no label, is named
    // after its query.
    await latency.locator('[data-custom-review]').click();
    await review.locator('[data-custom-install]').click();
    await expect(review).toHaveCount(0);
    const installed = page.locator('[data-custom-extra="api-latency"]');
    await expect(installed).toHaveCount(1);
    await installed.locator('[data-custom-open]').click();
    const drawn = page.locator('[data-custom-page="api-latency"]');
    await drawn.waitFor();
    const row = drawn.locator('[data-custom-view="errors"] [data-custom-table] tr');
    await expect(row).toHaveCount(1);
    await expect(row.locator('td').first()).toHaveText('errors');
    await expect(drawn.locator('[data-custom-view="p99"] [data-custom-line]')).toHaveCount(3);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${w}-page-labelless-row-v2`);
  });
}
