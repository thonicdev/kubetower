import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'nightly-export-of-every-invoice-to-the-accounting-archive-7f9c6d5b4-x2k8p';

/* Pod Debugging in the whole console: nothing to scroll sideways, and a phone cuts no word. */
for (const [scene, ready] of [
  ['extra-pending', 'main [data-row]'],
  ['extra-pending-pod', '[data-matrix]'],
] as const) {
  for (const width of [320, 390, 820, 1280]) {
    test(`at ${String(width)}, ${scene} scrolls no box sideways, long names included`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator(ready).first().waitFor();
      const read = () =>
        page.evaluate(() => {
          const all = [...document.querySelectorAll('main *')].filter((e) => e.closest('[data-filters]') === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth);
          return {
            past: all.filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 40)),
            cut: [...document.querySelectorAll('main [data-row] *, [data-fit-list] *')].filter((e) => all.includes(e) && getComputedStyle(e).overflowX !== 'visible').map((e) => e.textContent),
          };
        });
      const drawn = await read();
      expect(drawn.past).toEqual([]);
      if (width < 640) expect(drawn.cut).toEqual([]);
      await page.locator('main [data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).past).toEqual([]);
    });
  }
}

test('a pod is picked by keyboard, and its request laid over the nodes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-pending&welcome=off');
  const pick = page.locator('main [data-row] button').first();
  await pick.focus();
  await page.keyboard.press('Enter');
  await expect(pick).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-fill="pod"]').first()).toBeVisible();
  await page.keyboard.press('Space');
  await expect(page.locator('[data-fill="pod"]')).toHaveCount(0);
});

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['extra-pending', 'extra-pending-pod', 'extra-pending-nominated']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      // The one it is about, whole.
      expect(await page.locator('main h1').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0).map((e) => e.textContent))).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}
