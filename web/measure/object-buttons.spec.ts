import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The row of buttons at the top of an object, on a phone: drawn 32px tall, 44px
 * to a finger, and none takes a press meant for its neighbor: neither Delete,
 * nor the narrow arrow joined to Shell. */
const OBJECTS = [
  ['a Pod', 'console-pods-open', ['Logs', 'Shell', 'Shell menu', 'Claude', 'Evict', 'Restart', 'Delete']],
  ['a Deployment', 'site-drawer', ['Logs', 'Restart', 'Scale', 'Delete']],
  ['a CronJob in KubeCron', 'console-kubecron-job', ['Run now', 'Suspend', 'Delete']],
] as const;

for (const width of [320, 390]) {
  test.describe(`at ${String(width)}`, () => {
    test.use({ viewport: { width, height: 844 }, hasTouch: true });
    for (const [what, scene, words] of OBJECTS) {
      test(`the actions of ${what} are small and take a finger`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        // KubeCron's page has the actions alone, an object's own page the whole row.
        const row = page.locator(scene === 'console-kubecron-job' ? '[role="group"][aria-label="Actions"]' : '[data-object-controls]');
        const buttons = row.getByRole('button');
        for (const word of words) await expect(row.getByRole('button', { name: word, exact: true })).toBeVisible();
        expect(await buttons.evaluateAll((all) => [...new Set(all.map((e) => Math.round(e.getBoundingClientRect().height)))])).toEqual([32]);
        expect(await buttons.evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))).toEqual([]);
        expect(await touchFaults(buttons)).toEqual([]);
        expect(await sideways(page)).toBe(0);
      });
    }
  });
}
