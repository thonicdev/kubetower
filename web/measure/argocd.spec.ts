import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'prometheus-example-monitoring-stack-with-a-name-that-goes-on-in-every-region';

/* The Delivery Center in the whole console: it scrolls one way, and a phone cuts no name. */
for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)}, the Delivery Center scrolls no box sideways, long names included`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd&welcome=off');
    await expect(page.locator('[data-project]').first()).toBeVisible();
    const read = () =>
      page.evaluate(() => {
        const inside = [...document.querySelectorAll('[data-app] *, [data-project] *, main')];
        return {
          past: inside.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0 && /auto|scroll/.test(getComputedStyle(e).overflowX)).length,
          cut: inside.filter((e) => e.clientWidth > 0 && getComputedStyle(e).overflowX === 'hidden' && e.scrollWidth > e.clientWidth).map((e) => e.textContent),
        };
      });
    expect(await read()).toEqual({ past: 0, cut: [] });
    await page.locator('[data-app] a > span:first-child > span > span, [data-project] > button').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
    const long = await read();
    expect(long.past).toBe(0);
    if (width < 640) expect(long.cut).toEqual([]);
  });
}

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box.
 *  Nor on a tablet or a small window, where a table that keeps its columns squeezes them. The longest word of the
 *  Flux table is a reason of 23 letters. */
for (const width of [320, 350, 360, 375, 390, 640, 820, 1024, 1280]) {
  for (const [scene, letters] of [['extra-argocd', 12], ['extra-argocd-flux', 24]] as const) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page, letters)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}

for (const [width, lines] of [[320, 3], [390, 2]] as const) {
  test(`at ${String(width)} in the console, the counts have the width, and the button leaves the name alone`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd&welcome=off');
    await page.locator('main [data-filters]').waitFor();
    const drawn = await page.evaluate(() => {
      const name = document.querySelector('main h1') as Element;
      const letters = document.createRange();
      letters.selectNodeContents(name);
      const button = [...document.querySelectorAll('main button')].find((b) => /Refresh|Reading/.test(b.textContent)) as Element;
      return {
        lines: new Set([...document.querySelectorAll('main [data-filters] li')].map((e) => Math.round(e.getBoundingClientRect().top))).size,
        apart: button.getBoundingClientRect().left - letters.getBoundingClientRect().right,
        below: (document.querySelector('main [data-filters]') as Element).getBoundingClientRect().top - button.getBoundingClientRect().bottom,
      };
    });
    expect(drawn.lines).toBeLessThanOrEqual(lines);
    expect(drawn.apart).toBeGreaterThan(0);
    expect(drawn.below).toBeGreaterThanOrEqual(-4);
  });
}
