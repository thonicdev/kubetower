import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* The page of one application (#502)                                         */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=console-app-healthy|degraded|unreadable|off`, at 1280 and 390 in the
 * dark theme: the components with their links, the four health parts, a part
 * the person may not read drawn apart from healthy and failing, and no
 * sideways scroll. `APP_PAGE_SHOTS=<dir>` writes the captures.
 */

test.use({ colorScheme: 'dark' });

const SHOTS = process.env['APP_PAGE_SHOTS'];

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

for (const width of [1280, 390]) {
  test(`a healthy application at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-app-healthy', width, '[data-component]');
    await expect(page.locator('[data-app-health]')).toHaveAttribute('data-app-health', 'healthy');
    await expect(page.locator('[data-component]')).toHaveCount(10);
    await expect(page.locator('[data-component="Deployment/games/mg-server"] [data-component-link]')).toHaveAttribute(
      'href',
      /\/deployments\/games\/mg-server$/,
    );
    for (const part of ['pods', 'rollouts', 'certificates']) {
      await expect(page.locator(`[data-part="${part}"]`)).toHaveAttribute('data-part-state', 'ok');
    }
    await expect(page.locator('[data-part="databases"]')).toHaveAttribute('data-part-state', 'none');
    await expect(page.locator('[data-entry="Ingress"] a')).toHaveAttribute('href', 'https://map.home.lan');
    await expect(page.locator('[data-chart="minigames-4.26.1"]')).toBeVisible();
    // No sentence in the page's body: labels, values and badges.
    await expect(page.locator('#panel p')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-app-healthy`);
  });

  test(`an application with a degraded part at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-app-degraded', width, '[data-component]');
    await expect(page.locator('[data-app-health]')).toHaveAttribute('data-app-health', 'degraded');
    await expect(page.locator('[data-part="certificates"]')).toHaveAttribute('data-part-state', 'failing');
    await expect(page.locator('[data-part="databases"]')).toHaveAttribute('data-part-state', 'failing');
    await expect(page.locator('[data-part="rollouts"]')).toHaveAttribute('data-part-state', 'progressing');
    // Pods short mid-rollout are on their way, not the fault.
    await expect(page.locator('[data-part="pods"]')).toHaveAttribute('data-part-state', 'progressing');
    // The partial mark's detail opens on a tap as on a hover (DetailTip).
    await expect(page.locator('[data-usage="cpu"] [data-detail-tip]:has([data-usage-partial]) button')).toHaveAttribute('title', '5 of 6 pods measured');
    await expect(page.locator('[data-entry="HTTPRoute"] a')).toHaveAttribute('href', 'https://api.shop.example.com');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-app-degraded`);
  });

  test(`an application with a part the person may not read at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-app-unreadable', width, '[data-component]');
    await expect(page.locator('[data-app-health]')).toHaveAttribute('data-app-health', 'unknown');
    const certificates = page.locator('[data-part="certificates"]');
    await expect(certificates).toHaveAttribute('data-part-state', 'unreadable');
    await expect(certificates).toContainText('unreadable');
    await expect(page.locator('[data-component-unread="NetworkPolicy"] [data-unreadable]')).toBeVisible();
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-app-unreadable`);
  });

  test(`the page while Applications is off at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-app-off', width, '[data-apps-off]');
    await expect(page.locator('[data-apps-off]')).toHaveText('Not enabled');
    await expect(page.locator('[data-component]')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-app-off`);
  });

  test(`an address with an unknown origin at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-app-bogus', width, '[data-app-page]');
    await expect(page.locator('[data-app-page] [data-state="absent"]')).toContainText('No such application');
    await expect(page.locator('[data-app-page]')).not.toContainText('Reading');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await shot(page, `${String(width)}-app-bogus`);
  });
}

test('a card opens its application, and the way back is the list', async ({ page }) => {
  await open(page, 'console-apps', 1280, '[data-app]');
  // The scene answers the list alone: what is asserted is where the card leads.
  await page.locator('[data-app="part-of/games/minigames"] [data-app-link]').click();
  await expect(page.locator('[data-app-page]')).toBeVisible();
  await page.locator('[data-page-back]').click();
  await expect(page.locator('[data-app]').first()).toBeVisible();
});
