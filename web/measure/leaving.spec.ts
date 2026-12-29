import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* A link that leaves the console: its icon stands on the line of its last
 * letters, right after them, at every width. */
async function icons(page: Page): Promise<{ text: string; lines: number; size: number }[]> {
  return page.locator('a[data-external] > [data-external-end]:visible').evaluateAll((all) =>
    all.map((end) => ({
      text: end.parentElement?.textContent ?? '',
      // The letters and the icon are one box, on one line.
      lines: end.getClientRects().length,
      size: Math.round(end.querySelector('svg')?.getBoundingClientRect().width ?? 0),
    })),
  );
}

for (const width of [320, 390, 1280]) {
  for (const [scene, open] of [
    ['argocd-app', undefined],
    ['argocd-app-long', undefined],
    ['security-workload', undefined],
    ['kubeadjust-no-prometheus', undefined],
    ['dns-no-metrics', 'Enable metrics'],
  ] as const) {
    test(`at ${String(width)}, the leaving links of ${scene} keep their icon with their last word`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}`);
      if (open !== undefined) await page.getByText(open).click();
      await expect(page.locator('a[data-external]').first()).toBeVisible();
      const seen = await icons(page);
      expect(seen.length).toBeGreaterThan(0);
      expect(seen.filter((one) => one.lines !== 1 || one.size !== 12)).toEqual([]);
      // At 320 these two are wider than the page whatever their links are: an
      // application by its last tab, a workload by its tabs and severities.
      if (width !== 320 || !/^(argocd-app|security-workload)/.test(scene)) expect(await sideways(page)).toBe(0);
    });
  }

  test(`at ${String(width)}, the flow UIs keep a button's box`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-netinspect-uis');
    await expect(page.locator('a[data-flow-ui] svg')).toHaveCount(2);
    expect(await sideways(page)).toBe(0);
  });
}
