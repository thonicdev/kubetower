import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* The one small choice, on its four places: one height and one frame, and a
 * finger's size on the narrowest phone. */
const PLACES = [
  ['console-extra-kafka-cluster', 'Topics as'],
  ['console-extra-redis-instance', 'Key list layout'],
  ['console-extra-redis-instance', 'String layout'],
  ['console-extra-events', 'Window'],
] as const;

for (const width of [320, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    // Touch without `isMobile`, as phone.spec does.
    test.use({ viewport: { width, height: 844 }, hasTouch: width === 320 });
    for (const [scene, name] of PLACES) {
      test(`${name} has the shared look`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        if (name === 'String layout') await page.locator('[data-key="session:ab12"] button').first().click();
        const group = page.locator('main').getByRole('group', { name, exact: true });
        await expect(group.locator('[aria-pressed="true"]')).toHaveCount(1);
        const look = await group.evaluate((e) => ({
          radius: getComputedStyle(e).borderRadius,
          heights: [...new Set([...e.children].map((b) => Math.round(b.getBoundingClientRect().height)))],
          narrow: Math.round(Math.min(...[...e.children].map((b) => b.getBoundingClientRect().width))),
          out: e.getBoundingClientRect().right - window.innerWidth,
        }));
        expect(look.heights).toEqual([width === 320 ? 44 : 26]);
        if (width === 320) expect(look.narrow).toBeGreaterThanOrEqual(44);
        expect(look.radius).toBe('7px');
        expect(look.out).toBeLessThanOrEqual(0);
        expect(await sideways(page)).toBe(0);
      });
    }
  });
}
