import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';
import { touchFaults } from './touch';

test.use({ hasTouch: true });

/** What says a container runs Java is on its page, not in the list. */
for (const scene of ['extra-runtime', 'extra-runtime-many']) phoneList({ scene, rows: '[data-jvm-container]', small: ':is([data-jvm-open], [data-name] a)', without: /^(java:|image|command|env)$/ });

/** The copy and JVM each have their 44 px, unseen: the image's line is as low as its text, and neither takes the other's press. */
for (const width of [320, 390]) {
  test(`at ${String(width)}, each copy and each JVM of Runtime has its own room in a low row`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-runtime&welcome=off');
    const controls = page.locator('main [data-phone-list] :is([data-jvm-open], [data-image-line] [data-copy-state])');
    await controls.first().waitFor();
    for (const control of await controls.all()) {
      await control.evaluate((e) => e.scrollIntoView({ block: 'center' }));
      expect(await touchFaults(control)).toEqual([]);
    }
    const tall = await page.locator('main [data-phone-list] [data-image-end]').evaluateAll((all) => Math.max(...all.map((e) => e.getBoundingClientRect().height)));
    expect(tall).toBeLessThanOrEqual(24);
  });
}
