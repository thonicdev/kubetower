import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* A link that leaves the console: its icon stands on the line of its last
 * word, in the room kept for it, at every width. */
async function icons(page: Page): Promise<{ text: string; apart: boolean; over: number; size: number }[]> {
  return page.locator('a[data-external]:has(> span.pr-4)').evaluateAll((all) =>
    all
      .filter((link) => link.checkVisibility())
      .map((link) => {
        const lines = [...(link.querySelector('span')?.getClientRects() ?? [])];
        const last = lines.at(-1);
        const icon = link.querySelector('svg')?.getBoundingClientRect();
        if (last === undefined || icon === undefined) throw new Error('a link with no line or no icon');
        const middle = icon.top + icon.height / 2;
        return { text: link.textContent ?? '', apart: middle < last.top || middle > last.bottom, over: Math.round(Math.max(0, icon.right - last.right, last.right - 16 - icon.left)), size: icon.width };
      }),
  );
}

for (const width of [320, 390, 1280]) {
  for (const [scene, open] of [
    ['argocd-app', undefined],
    ['argocd-app-long', undefined],
    ['argocd-neither', undefined],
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
      expect(seen.filter((one) => one.apart || one.over > 1 || one.size !== 12)).toEqual([]);
      expect(await sideways(page)).toBe(0);
    });
  }

  test(`at ${String(width)}, the flow UIs keep a button's box`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-netinspect-uis');
    await expect(page.locator('a[data-flow-ui] svg')).toHaveCount(2);
    expect(await sideways(page)).toBe(0);
  });
}
