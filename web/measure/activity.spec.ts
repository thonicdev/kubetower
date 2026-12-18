import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* A pod's Activity tab, with Event Intelligence on (#669)                    */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=console-activity-on` and `?scene=console-activity-quiet`, at 1280 and
 * 390 in the dark theme. Where events happened, the timeline is drawn with its
 * five ticks; for a pod nothing happened to, there is no timeline and no axis,
 * only "None". No sideways scroll either way.
 */

test.use({ colorScheme: 'dark' });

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

for (const width of [1280, 390]) {
  test(`a pod with events draws its timeline and axis at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-activity-on', width, '[data-timeline]');
    await expect(page.locator('[data-timeline] [data-axis] [data-tick]')).toHaveCount(5);
    await expect(page.locator('[data-none]')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  });

  test(`a pod nothing happened to draws no timeline and no axis at ${String(width)}`, async ({ page }) => {
    await open(page, 'console-activity-quiet', width, '[data-none]');
    await expect(page.locator('[data-none]')).toHaveText('None');
    await expect(page.locator('[data-timeline]')).toHaveCount(0);
    await expect(page.locator('[data-tick]')).toHaveCount(0);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  });
}
