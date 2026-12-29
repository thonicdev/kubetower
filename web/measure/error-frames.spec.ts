import { expect, test } from '@playwright/test';
import { cutText } from './words';
import { sideways } from './sideways';

/** The two frames every page draws in the place of what it could not read, a request that failed and
 *  a read that was refused: what they say stays in them, whatever address it holds. */
const FRAMES = [
  { scene: 'console-extra-cnpg-failed', role: 'alert', says: 'in the time it was given' },
  { scene: 'console-extra-cnpg-failed-long', role: 'alert', says: '/namespaces/shop/clusters/orders": the connection was reset' },
  { scene: 'console-refused', role: 'status', says: 'may not list the nodes' },
  { scene: 'console-refused-long', role: 'status', says: 'first.last@example.com" cannot list resource "nodes"' },
] as const;

for (const width of [320, 390, 1280]) {
  for (const { scene, role, says } of FRAMES) {
    test(`at ${String(width)}, what ${scene} says is read whole in its frame`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${scene}&welcome=off`);
      const frame = page.locator('main').getByRole(role).filter({ hasText: says }).first();
      await expect(frame).toBeVisible();
      // The words themselves, not the box they are in: a word too long leaves its box as it was.
      const past = await frame.evaluate((e) => {
        const edge = e.getBoundingClientRect().right;
        const words = document.createRange();
        words.selectNodeContents(e);
        return [...words.getClientRects()].filter((r) => r.right > edge).length;
      });
      expect(past).toBe(0);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
    });
  }
}
