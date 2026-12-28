import { expect, test } from '@playwright/test';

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
