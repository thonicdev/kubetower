import { expect, test } from '@playwright/test';
import { px, show } from './layoutkit';

/*
 * The hotbar pager at the foot of the rail: `‹ n ›` across the rail's 56px,
 * two 16px arrows and a 24px number side by side, inside the rail; and no
 * pager where every tile is on the bar on screen.
 */
for (const width of [1280, 390]) {
  test(`the hotbar pager fills the rail's width, inside it, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await show(page, 'console-bars-three');
    await page.locator('#rail [data-bar-pager]').waitFor();

    const reading = await page.evaluate(() => {
      const rect = (element: Element | null) => {
        if (element === null) throw new Error('missing element');
        const box = element.getBoundingClientRect();
        return { left: box.left, right: box.right, top: box.top, bottom: box.bottom, width: box.width };
      };
      const rail = document.getElementById('rail');
      const pager = rail?.querySelector('[data-bar-pager]') ?? null;
      return {
        rail: rect(rail),
        previous: rect(pager?.querySelector('[aria-label="Previous hotbar"]') ?? null),
        number: rect(pager?.querySelector('[aria-live="polite"]') ?? null),
        next: rect(pager?.querySelector('[aria-label="Next hotbar"]') ?? null),
      };
    });
    const { rail, previous, number, next } = reading;
    expect(previous.width, `the previous arrow is ${px(previous.width)}`).toBeCloseTo(16, 0);
    expect(next.width, `the next arrow is ${px(next.width)}`).toBeCloseTo(16, 0);
    expect(number.width, `the number is ${px(number.width)}`).toBeCloseTo(24, 0);
    // Side by side, in order, and none past the rail's edges.
    expect(previous.right, 'the previous arrow overlaps the number').toBeLessThanOrEqual(number.left + 0.5);
    expect(number.right, 'the number overlaps the next arrow').toBeLessThanOrEqual(next.left + 0.5);
    expect(previous.left, `the previous arrow starts at ${px(previous.left)}, left of the rail`).toBeGreaterThanOrEqual(rail.left - 0.5);
    expect(next.right, `the next arrow ends at ${px(next.right)}, past the rail's ${px(rail.right)}`).toBeLessThanOrEqual(rail.right + 0.5);
    for (const part of [previous, number, next]) {
      expect(part.top, 'a part of the pager is on another line').toBeCloseTo(number.top, 0);
    }
  });

  test(`no hotbar pager with every tile on the bar on screen, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await show(page, 'console-bars-one');
    await page.locator('#page').waitFor();
    await expect(page.locator('[data-bar-pager]')).toHaveCount(0);
  });
}
