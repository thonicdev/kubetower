import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* -------------------------------------------------------------------------- */
/* Settings › About: the version, the update and its one button               */
/* -------------------------------------------------------------------------- */

test.use({ hasTouch: true });

const CARD = '[data-about]';

for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)}, nothing of About is cut at any step of an update`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const step of ['idle', 'downloading', 'verifying', 'ready', 'installing', 'stalled', 'failed', 'manual', 'auto-ready', 'auto-failed', 'auto-password']) {
      await page.goto(`/?scene=console-update-${step}`);
      await page.locator(`${CARD} [data-update]`).waitFor();
      const cut = await page.locator(CARD).evaluate((card) => {
        const edge = card.getBoundingClientRect().right;
        const out: string[] = [];
        for (const el of card.querySelectorAll<HTMLElement>('*')) {
          const box = el.getBoundingClientRect();
          if (box.width === 0 || el.closest('.sr-only') !== null) continue;
          if (box.right > edge + 0.5) out.push(`outside: ${el.textContent.slice(0, 40)}`);
          if (getComputedStyle(el).overflowX !== 'visible' && el.scrollWidth > el.clientWidth + 1) out.push(`cut: ${el.textContent.slice(0, 40)}`);
        }
        return out;
      });
      expect(cut, step).toEqual([]);
      // Its line has the button: no banner repeats it.
      expect(await page.locator('[data-update-banner]').count(), step).toBe(0);
      expect(await sideways(page), step).toBe(0);
    }
  });
}

for (const width of [320, 390]) {
  test(`at ${String(width)}, the buttons of About and the release's link take a finger`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const step of ['idle', 'ready', 'failed']) {
      await page.goto(`/?scene=console-update-${step}`);
      await page.locator(`${CARD} [data-update]`).waitFor();
      const buttons = page.locator(`${CARD} :is(button, [data-release])`);
      expect(await buttons.count(), step).toBeGreaterThan(2);
      expect(await touchFaults(buttons), step).toEqual([]);
    }
  });
}
