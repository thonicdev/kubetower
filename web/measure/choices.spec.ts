import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The one small choice, on its four places: one height and one frame, small
 * on a phone too, where a finger's 44 px are past the drawing. */
const PLACES = [
  ['console-extra-kafka-cluster', 'Topics as'],
  ['console-extra-redis-instance', 'Key list layout'],
  ['console-extra-redis-instance', 'String layout'],
  ['console-extra-events', 'Window'],
] as const;

for (const width of [320, 390, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    // Touch without `isMobile`, as phone.spec does.
    test.use({ viewport: { width, height: 844 }, hasTouch: width < 640 });
    for (const [scene, name] of PLACES) {
      test(`${name} has the shared look`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        if (name === 'String layout') await page.locator('[data-key="session:ab12"] button').first().click();
        const group = page.locator('main').getByRole('group', { name, exact: true });
        await expect(group.locator('[aria-pressed="true"]')).toHaveCount(1);
        const look = await group.evaluate((e) => ({
          radius: getComputedStyle(e).borderRadius,
          heights: [...new Set([...e.children].map((b) => Math.round(b.getBoundingClientRect().height)))],
          tall: Math.round(e.getBoundingClientRect().height),
          out: e.getBoundingClientRect().right - window.innerWidth,
        }));
        expect(look.heights).toHaveLength(1);
        expect(look.tall).toBeGreaterThanOrEqual(28);
        expect(look.tall).toBeLessThanOrEqual(32);
        if (width < 640) {
          await group.evaluate((e) => e.scrollIntoView({ block: 'center' }));
          expect(await touchFaults(group.getByRole('button'))).toEqual([]);
        }
        if (name === 'String layout' && width === 390) {
          // What was decoded stays beside the choice.
          const [choice, mark] = [await group.boundingBox(), await page.locator('[data-decoded]').first().boundingBox()];
          expect(mark?.y ?? 0).toBeLessThan((choice?.y ?? 0) + (choice?.height ?? 0));
        }
        expect(look.radius).toBe('7px');
        expect(look.out).toBeLessThanOrEqual(0);
        expect(await sideways(page)).toBe(0);
      });
    }
  });
}
