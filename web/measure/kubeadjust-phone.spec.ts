import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';

test.use({ hasTouch: true });

for (const scene of ['extra-kubeadjust', 'extra-kubeadjust-many']) phoneList({ scene, rows: '[data-namespace-card]', small: '[data-name] a' });

/** "none set" is a word for a figure: as low as one. */
for (const width of [320, 390]) {
  test(`at ${String(width)}, a namespace with no request says so on one line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubeadjust-many&welcome=off');
    const ratios = page.locator('main [data-ratio]');
    await ratios.first().waitFor();
    expect(await page.locator('main [data-ratio]', { hasText: 'none set' }).count()).toBe(2);
    expect(await ratios.evaluateAll((all) => new Set(all.map((e) => Math.round(e.getBoundingClientRect().height))).size)).toBe(1);
  });
}
