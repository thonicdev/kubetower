import { expect, test } from '@playwright/test';

/** The page of a heading: nothing goes sideways, no tile's words are cut, and a
 *  refused kind has no figure. */
for (const width of [1280, 820, 390, 320]) {
  test(`the Workloads page holds in its column at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript(() => {
      if (window.innerWidth < 700) localStorage.setItem('kubetower.menu.mode', 'hidden');
    });
    await page.goto('/?scene=group-workloads');
    await page.waitForSelector('[data-group-page] table');
    const reading = await page.evaluate(() => {
      const main = document.querySelector('main');
      return {
        sideways: main === null ? -1 : main.scrollWidth - main.clientWidth,
        cut: [...document.querySelectorAll<HTMLElement>('[data-kind-tile] *')]
          // A word for a screen reader alone is a pixel wide.
          .filter((one) => !one.classList.contains('sr-only'))
          .filter((one) => one.scrollWidth > one.clientWidth + 1 && getComputedStyle(one).display !== 'inline')
          .map((one) => one.textContent),
      };
    });
    expect(reading).toEqual({ sideways: 0, cut: [] });
    // What is wrong is read whole on a phone, where nothing can be hovered.
    if (width < 700) {
      const cutWhy = await page.locator('[data-group-page] tbody td:nth-child(4) > span').evaluateAll((all) => all.filter((one) => one.scrollWidth > one.clientWidth).length);
      expect(cutWhy).toBe(0);
    }
    await expect(page.locator('[data-kind-tile="statefulsets"]')).toHaveText('StatefulSetsRefused');
  });
}
