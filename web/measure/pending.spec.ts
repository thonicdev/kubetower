import { expect, test } from '@playwright/test';

const LONG = 'nightly-export-of-every-invoice-to-the-accounting-archive-7f9c6d5b4-x2k8p';

/* Pod Debugging in the whole console: nothing to scroll sideways, and a phone cuts no word. */
for (const [scene, ready] of [
  ['extra-pending', '[data-row]'],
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
            cut: [...document.querySelectorAll('[data-row] *, [data-fit-list] *')].filter((e) => all.includes(e) && getComputedStyle(e).overflowX !== 'visible').map((e) => e.textContent),
          };
        });
      const drawn = await read();
      expect(drawn.past).toEqual([]);
      if (width < 640) expect(drawn.cut).toEqual([]);
      await page.locator('[data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).past).toEqual([]);
    });
  }
}

test('a pod is picked by keyboard, and its request laid over the nodes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-pending&welcome=off');
  const pick = page.locator('[data-row] button').first();
  await pick.focus();
  await page.keyboard.press('Enter');
  await expect(pick).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-fill="pod"]').first()).toBeVisible();
  await page.keyboard.press('Space');
  await expect(page.locator('[data-fill="pod"]')).toHaveCount(0);
});
