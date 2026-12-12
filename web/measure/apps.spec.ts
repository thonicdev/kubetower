import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Applications (#501)                                                        */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=console-apps` and `?scene=console-apps-choose`, at 1280 and 390 in
 * the dark theme: the cards in their four states with no sideways scroll, the
 * filters, and the namespaces offered where the cluster is too large.
 * `APPS_SHOTS=<dir>` writes the captures.
 */

test.use({ colorScheme: 'dark' });

const SHOTS = process.env['APPS_SHOTS'];

async function open(page: Page, scene: string, width: number, ready: string): Promise<void> {
  await page.setViewportSize({ width, height: 900 });
  await page.goto(`/?scene=${scene}`);
  await page.waitForSelector(ready);
}

async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    const panel = document.getElementById('panel');
    const own = panel === null ? 0 : panel.scrollWidth - panel.clientWidth;
    return Math.max(doc.scrollWidth - doc.clientWidth, own);
  });
}

async function shot(page: Page, name: string): Promise<void> {
  if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
}

test('Applications is a top-level entry of the menu, ahead of the headings', async ({ page }) => {
  await open(page, 'console-apps', 1280, '[data-app]');
  const entry = page.locator('#menu [data-group="apps"][data-entry]');
  await expect(entry.locator('a[href^="/c/"][href*="/apps"]')).toBeVisible();
  await expect(entry.locator('details')).toHaveCount(0);
  const order = await page.locator('#menu [data-group]').evaluateAll((els) => els.map((el) => el.getAttribute('data-group')));
  expect(order.indexOf('apps')).toBeLessThan(order.indexOf('cluster'));
});

for (const width of [1280, 390]) {
  test(`the cards at ${String(width)}: four states, no sideways scroll`, async ({ page }) => {
    await open(page, 'console-apps', width, '[data-app]');
    await expect(page.locator('[data-app]')).toHaveCount(6);
    for (const health of ['healthy', 'degraded', 'stopped', 'unknown']) {
      await expect(page.locator(`[data-app][data-health="${health}"]`).first()).toBeVisible();
    }
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    // A disabled Start is drawn dimmed, as Stop is.
    const start = page.locator('[data-app-action="start"]').first();
    await expect(start).toBeDisabled();
    expect(await start.evaluate((el) => Number(getComputedStyle(el).opacity))).toBeLessThan(1);
    // Every card inside the viewport's width.
    for (const box of await page.locator('[data-app]').evaluateAll((els) =>
      els.map((el) => el.getBoundingClientRect().right),
    )) {
      expect(box).toBeLessThanOrEqual(width);
    }
    await shot(page, `${String(width)}-applications`);
  });

  test(`the filters at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-apps', width, '[data-app]');
    await page.click('[data-app-filter="degraded"]');
    await expect(page.locator('[data-app]')).toHaveCount(1);
    await expect(page.locator('[data-app][data-health="degraded"]')).toHaveCount(1);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-applications-filter-degraded`);
    await page.click('[data-app-filter="stopped"]');
    await expect(page.locator('[data-app]')).toHaveCount(1);
    await page.click('[data-app-filter="running"]');
    // Healthy alone: the dashed wiki, its health unread, is under All only.
    await expect(page.locator('[data-app]')).toHaveCount(3);
    await expect(page.locator('[data-app][data-health="unknown"]')).toHaveCount(0);
    await shot(page, `${String(width)}-applications-filter-running`);
  });

  test(`every workload kind refused at ${String(width)}: one line, no card`, async ({ page }) => {
    await open(page, 'console-apps-denied', width, '#page');
    await expect(page.locator('#page')).toContainText('you may not list Deployment');
    await expect(page.locator('[data-app]')).toHaveCount(0);
    await expect(page.locator('#page')).not.toContainText('No application');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-applications-denied`);
  });

  test(`choose a namespace at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-apps-choose', width, '[data-choose-namespace] [data-namespace]');
    await expect(page.locator('[data-app]')).toHaveCount(0);
    await expect(page.locator('[data-choose-namespace] [data-namespace]')).toHaveCount(6);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-applications-choose-namespace`);
  });
}
