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

  test(`at ${String(width)}, the Node shell's default image stays in its card`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=settings-node-shell');
    const card = page.locator('section', { has: page.getByRole('heading', { name: 'Node shell' }) });
    const image = card.locator('code');
    await expect(image).toHaveText(/^alpine:3\.25@sha256:[0-9a-f]{64}$/);
    const [inner, outer] = [await image.boundingBox(), await card.boundingBox()];
    expect((inner?.x ?? 0) + (inner?.width ?? 0)).toBeLessThanOrEqual((outer?.x ?? 0) + (outer?.width ?? 0));
    expect(await sideways(page)).toBe(0);
  });
}

for (const width of [320, 390, 640, 820, 1280]) {
  test(`at ${String(width)}, the longest name of a CronJob and its namespace are read whole, its verbs in sight`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-kubecron-long');
    const head = page.locator('main [data-page-header]');
    await expect(page.locator('[data-run]').first()).toBeVisible();
    await expect(head.getByRole('heading', { level: 1 })).toHaveText(/^.{52}$/);
    for (const part of [head.getByRole('heading', { level: 1 }), head.locator('[data-header-context]')]) {
      expect(await part.evaluate((e) => [e.scrollWidth - e.clientWidth, e.scrollHeight - e.clientHeight])).toEqual([0, 0]);
    }
    for (const verb of ['Run now', 'Suspend', 'Delete', 'Refresh']) {
      const box = await head.getByRole('button', { name: verb }).boundingBox();
      expect(box?.x ?? -1).toBeGreaterThanOrEqual(0);
      expect((box?.x ?? width) + (box?.width ?? 1)).toBeLessThanOrEqual(width);
    }
    expect(await sideways(page)).toBe(0);
  });
}
