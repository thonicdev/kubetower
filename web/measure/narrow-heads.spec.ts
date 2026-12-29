import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

for (const width of [390, 820, 1280]) {
  test(`at ${String(width)}, a CronJob's name is read beside or above its verbs`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-kubecron-job');
    const head = page.locator('main [data-page-header]');
    await expect(head.getByRole('button', { name: 'Delete' })).toBeVisible();
    // Squeezed to nothing, the heading is still in the document: its length says it.
    await expect(page.locator('[data-run]').first()).toBeVisible();
    expect((await head.getByRole('heading', { level: 1 }).boundingBox())?.width ?? 0).toBeGreaterThan(180);
    expect(await sideways(page)).toBe(0);
  });
}
