import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The one filter box: its magnifier, its height, and that it fits the
 * narrowest phone under a finger. */
const SCENES = [
  'console-extra-argocd',
  'console-extra-netinspect',
  'console-extra-security',
  'console-extra-kafka-cluster',
  'console-extra-kafka-groups',
  'console-extra-kafka-acls',
  'console-extra-runtime',
  'console-pods',
];

for (const width of [320, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    // Touch without `isMobile`, as phone.spec does.
    test.use({ viewport: { width, height: 844 }, hasTouch: width === 320 });
    for (const scene of SCENES) {
      test(`the filter box of ${scene}`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        const box = page.locator('main [data-filter-box]').first();
        const field = box.getByRole('searchbox');
        await field.scrollIntoViewIfNeeded();
        const size = await field.boundingBox();
        // Drawn 32px tall, and 44px to a finger; the lists' box is as tall as the button joined to it.
        expect(Math.round(size?.height ?? 0)).toBe(width === 320 && scene === 'console-pods' ? 44 : 32);
        if (width === 320) {
          await field.evaluate((e) => e.scrollIntoView({ block: 'center' }));
          expect(await touchFaults(field)).toEqual([]);
        }
        expect((size?.x ?? 0) + (size?.width ?? 0)).toBeLessThanOrEqual(width);
        // What the empty field says is read whole.
        const cut = await field.evaluate((e: HTMLInputElement) => {
          // The same words as text, in the same box: a field says how far its text runs, not its hint.
          const [type, value] = [e.type, e.value];
          e.type = 'text';
          e.value = e.placeholder;
          const past = e.scrollWidth - e.clientWidth;
          e.value = value;
          e.type = type;
          return past;
        });
        expect(cut).toBeLessThanOrEqual(0);
        // A press on the magnifier puts the cursor in the field.
        const glass = await box.locator('svg').first().boundingBox();
        if (glass === null) throw new Error('no magnifier');
        await page.mouse.click(glass.x + glass.width / 2, glass.y + glass.height / 2);
        await expect(field).toBeFocused();
        expect(await sideways(page)).toBe(0);
      });
    }
  });
}
