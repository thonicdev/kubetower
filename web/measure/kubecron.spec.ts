import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'nightly-export-of-every-invoice-to-the-accounting-archive-of-the-region';

/* KubeCron in the whole console: its table and its timeline fit their room. */
for (const scene of ['extra-kubecron', 'extra-kubecron-odd']) {
  for (const width of [320, 390, 820, 1280]) {
    test(`at ${String(width)}, ${scene} scrolls no box sideways and cuts nothing, long names included`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await expect(page.locator('[data-heatmap-weeks]')).toBeVisible();
      await expect(page.locator('[data-cronjob]').first()).toBeVisible();
      const read = () =>
        page.evaluate(() => {
          const table = document.querySelector('[data-cronjob]')?.closest('table') as HTMLElement;
          const weeks = document.querySelector('[data-heatmap-weeks]') as HTMLElement;
          return {
            table: (table.parentElement as HTMLElement).scrollWidth - (table.parentElement as HTMLElement).clientWidth,
            weeks: weeks.scrollWidth - weeks.clientWidth,
            cut: [...table.querySelectorAll('td, td *')].filter((e) => e.clientWidth > 0 && getComputedStyle(e).overflowX !== 'visible' && e.scrollWidth > e.clientWidth).map((e) => e.textContent),
          };
        });
      expect(await read()).toEqual({ table: 0, weeks: 0, cut: [] });
      const columns = await page.locator('[data-cronjob]').first().locator('td:visible').count();
      if (width < 640) expect(columns).toBe(3);
      await page.locator('[data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).table).toBe(0);
    });
  }
}

test('at 390, the timeline goes back by the weeks it shows, to the first', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=console-extra-kubecron&welcome=off');
  const box = page.locator('[data-heatmap-weeks]');
  await expect(box).toBeVisible();
  const weeks = Number(await box.getAttribute('data-heatmap-weeks'));
  expect(weeks).toBeGreaterThan(10);
  expect(weeks).toBeLessThan(30);
  const first = () => page.locator('[data-day]').first().getAttribute('data-day');
  const newest = await first();
  await page.getByRole('button', { name: 'Earlier' }).click();
  expect((await first())! < newest!).toBe(true);
});

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['extra-kubecron', 'extra-kubecron-odd', 'kubecron-job']) {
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

for (const [width, lines] of [[320, 3], [390, 2]] as const) {
  test(`at ${String(width)} in the console, the counts have the width, and the button leaves the name alone`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubecron&welcome=off');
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
