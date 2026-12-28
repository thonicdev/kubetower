import { expect, test } from '@playwright/test';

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
