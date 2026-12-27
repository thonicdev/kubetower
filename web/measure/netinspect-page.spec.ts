import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* Network Inspector's page in the whole console, each of its lists open. */

for (const width of [320, 390, 820, 1280]) {
  for (const [scene, lists] of [
    ['console-extra-netinspect', ['policies', 'namespaces', 'flows', 'pods']],
    ['console-extra-netinspect-namespace', []],
  ] as const) {
    test(`at ${String(width)}, ${scene} is no wider than the screen`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=${scene}`);
      await expect(page.locator('[data-pods] tbody tr').first()).toBeVisible();
      expect(await sideways(page)).toBe(0);
      for (const list of lists) {
        await page.locator(`[data-list-tab="${list}"]`).click();
        await expect(page.locator({ policies: '[data-policies]', namespaces: '[data-namespaces]', flows: '[data-flow-table]', pods: '[data-pods]' }[list])).toBeVisible();
        expect(await sideways(page), list).toBe(0);
      }
    });
  }
}
