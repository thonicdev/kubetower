import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The one row of tabs, to a finger on the narrowest phone and on a computer:
 * its height, and every tab whole in a row that never scrolls. */
const SCENES = [
  'console-extra-kafka-cluster',
  'console-extra-kafka-group',
  'console-extra-kafka-topic',
  'console-extra-security',
  'console-extra-security-workload',
  'console-extra-argocd-app',
  'extra-cnpg-table-page',
  'console-pods-open',
];

for (const width of [320, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: width === 320 });
    for (const scene of SCENES) {
      test(`the tabs of ${scene}`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        const row = page.locator('[data-tabs] [role="tablist"]').first();
        await row.waitFor();
        const tabs = row.getByRole('tab');
        // The last tab, the furthest from where the row starts.
        const last = tabs.last();
        const before = await page.evaluate(() => window.scrollY);
        await last.click();
        await expect(last).toHaveAttribute('aria-selected', 'true');
        const seen = await row.evaluate((e) => {
          const room = e.getBoundingClientRect();
          const out = [...e.children].filter((t) => { const at = t.getBoundingClientRect(); return at.left < room.left - 1 || at.right > room.right + 1 || t.scrollWidth > t.clientWidth; }).map((t) => t.textContent);
          return { out, past: e.scrollWidth - e.clientWidth, tall: Math.round(Math.max(...[...e.children].map((t) => t.getBoundingClientRect().height))), lines: new Set([...e.children].map((t) => t.getBoundingClientRect().top)).size, line: getComputedStyle(e.parentElement!).borderBottomWidth };
        });
        expect(seen.out).toEqual([]);
        expect(seen.past).toBe(0);
        if (width === 1280) expect(seen.lines).toBe(1);
        expect(seen.line).toBe('1px');
        // Drawn small under a finger too: its 44 px are past the drawing.
        expect(seen.tall).toBeLessThanOrEqual(38);
        if (width === 320) expect(await touchFaults(tabs)).toEqual([]);
        expect(await page.evaluate(() => window.scrollY)).toBe(before);
        // The resources of an application are a table wider than the phone's screen: its last tab is not that one.
        // At 320 these two are wider than the page under their last tab, whatever the tabs are.
        if (width !== 320 || !/security-workload|cnpg-table/.test(scene)) expect(await sideways(page)).toBe(0);
      });
    }
  });
}
