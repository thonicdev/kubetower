import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* Pages of extras that were wider than a phone's screen, in the whole console. */
for (const width of [320, 390, 820]) {
  for (const [scene, ready] of [
    ['dns', '[data-zone]'],
    ['dns-zones', '[data-zone]'],
    ['pending', '[data-node-bars] [data-node]'],
    ['pending-pod', '[data-node-bars] [data-node]'],
    ['pending-nominated', '[data-node-bars] [data-node]'],
  ] as const) {
    test(`at ${String(width)}, ${scene} is no wider than the screen`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}`);
      await expect(page.locator(ready).first()).toBeVisible();
      expect(await sideways(page)).toBe(0);
      // A bar squeezed to nothing says nothing: each keeps a length to read.
      const bars = await page.locator('[data-node] [data-fill="requested"]').evaluateAll((all) => all.map((e) => e.parentElement?.clientWidth ?? 0));
      const quotas = await page.locator('[data-quota-bar]').evaluateAll((all) => all.map((e) => e.clientWidth));
      expect(quotas.length > 0).toBe(scene === 'pending');
      expect(bars.length > 0).toBe(scene.startsWith('pending'));
      expect([...bars, ...quotas].filter((length) => length < 40)).toEqual([]);
    });
  }
}
