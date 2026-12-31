import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* A console with no cluster: the line, its whole paths, and no scroll. */
const LINES = {
  none: ['No kubeconfig', 1],
  'none-long': ['No kubeconfig', 2],
  unreadable: ['Kubeconfig not readable', 1],
  empty: ['No context', 1],
} as const;

for (const width of [320, 390, 640, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: width < 640 });
    for (const [which, [title, files]] of Object.entries(LINES)) {
      test(`${which} on the home and in Settings`, async ({ page }) => {
        await page.goto(`/?scene=no-kubeconfig-${which}&welcome=off`);
        const notice = page.locator('main [data-no-clusters]');
        await expect(notice.locator('p')).toHaveCount(files + 1);
        await expect(notice.locator('p').first()).toHaveText(title);
        expect(await notice.locator('p').evaluateAll((all) => all.filter((p) => p.scrollWidth > p.clientWidth).length)).toBe(0);
        expect(await sideways(page)).toBe(0);
        // The rail's mark is whole inside its 56 pixels.
        const mark = await page.locator('#rail [role="status"] svg').first().boundingBox();
        expect(mark?.x ?? -1).toBeGreaterThanOrEqual(0);
        expect((mark?.x ?? 0) + (mark?.width ?? 99)).toBeLessThanOrEqual(56);

        await page.goto(`/?scene=no-kubeconfig-${which}-settings&welcome=off`);
        await expect(page.locator('[data-kubeconfig]')).toBeVisible();
        await expect(page.locator('[data-unread]')).toHaveCount(0);
        expect(await sideways(page)).toBe(0);
      });
    }
  });
}
