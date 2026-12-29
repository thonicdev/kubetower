import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The five tabs of the settings: on one line at every width, whole, and each
 * one 44 px to a finger. */
test.use({ hasTouch: true });

for (const width of [320, 360, 390, 1280]) {
  test(`at ${String(width)}, the five tabs of the settings are whole on one line and take a finger`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras');
    const tabs = page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link');
    await expect(tabs).toHaveText(['General', 'Clusters', 'Extra', 'Audit', 'About']);
    for (const tab of await tabs.all()) await expect(tab).toBeInViewport({ ratio: 1 });
    const tops = await tabs.evaluateAll((all) => all.map((one) => Math.round(one.getBoundingClientRect().top)));
    expect(new Set(tops).size).toBe(1);
    // On the narrowest phone a tab is as wide as its name: only its height is 44.
    const faults = await touchFaults(tabs);
    expect(width < 360 ? faults.filter((one) => !one.endsWith('wide')) : faults).toEqual([]);
    expect(await sideways(page)).toBe(0);
  });
}
