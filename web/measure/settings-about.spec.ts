import { expect, test, type Page } from '@playwright/test';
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
      expect(await page.locator(`${CARD} [data-update] [data-pill]`).first().textContent(), step).toBe(/^(download|verify|install)ing$/.test(step) ? 'Update 0.1.3' : '0.1.3 available');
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
  test(`at ${String(width)}, the buttons of About and its links take a finger`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const step of ['idle', 'ready', 'failed']) {
      await page.goto(`/?scene=console-update-${step}`);
      await page.locator(`${CARD} [data-update]`).waitFor();
      const buttons = page.locator(`${CARD} :is(button, a)`);
      expect(await buttons.count(), step).toBeGreaterThan(2);
      expect(await touchFaults(buttons), step).toEqual([]);
    }
  });
}

/** The banner of the other tabs: it says what it is about on its left at every step, and the version once. */
for (const width of [320, 390, 1280]) {
  test(`at ${String(width)}, the update banner is whole and named at every step`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const step of ['idle', 'downloading', 'verifying', 'ready', 'installing', 'stalled', 'failed', 'manual', 'auto-ready', 'auto-failed', 'auto-password']) {
      await page.goto(`/?scene=console-banner-${step}`);
      const banner = page.locator('[data-update-banner]');
      await banner.waitFor();
      const text = (await banner.textContent()) ?? '';
      const left = /ready|stalled|password/.test(step) ? 'Update ready' : /ing$/.test(step) ? 'Update' : 'Update available';
      expect(await banner.locator('[data-update-title]').textContent(), step).toBe(left);
      // A failed download names its file, whose name has the version too.
      expect(text.split('0.1.3').length - 1, step).toBe(step === 'failed' ? 2 : 1);
      const cut = await banner.evaluate((e) => {
        const edge = e.getBoundingClientRect().right;
        return [...e.querySelectorAll('*')].filter((c) => c.getBoundingClientRect().right > edge + 0.5).map((c) => c.textContent);
      });
      expect(cut, step).toEqual([]);
      expect(await sideways(page), step).toBe(0);
    }
  });
}

/** Where the middle line of `at` is, down the page. */
async function middleOf(page: Page, at: string): Promise<number> {
  const box = await page.locator(at).boundingBox();
  if (box === null) throw new Error(`${at} is not drawn`);
  return box.y + box.height / 2;
}

/** Beside the button, the Password pill and its word are on the button's middle line. */
for (const width of [320, 390, 1280]) {
  test(`at ${String(width)}, the Password pill and the button share their middle line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-banner-auto-password');
    const middle = (at: string): Promise<number> => middleOf(page, `[data-update-banner] ${at}`);
    await page.locator('[data-update-banner] [data-update-restart]').waitFor();
    const button = await middle('[data-update-restart]');
    for (const at of ['[data-update-password] > *', '[data-update-password] > * > *']) expect(Math.abs((await middle(at)) - button), at).toBeLessThanOrEqual(1);
  });
}

/** And so is the Ready pill of About, where the two are on one line. */
test('at 1280, the Ready pill of About and its button share their middle line', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-update-ready');
  await page.locator(`${CARD} [data-update-restart]`).waitFor();
  const button = await middleOf(page, `${CARD} [data-update-restart]`);
  expect(Math.abs((await middleOf(page, `${CARD} [data-update-step="ready"] > *`)) - button)).toBeLessThanOrEqual(1);
});
