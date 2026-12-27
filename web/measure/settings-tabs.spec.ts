import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* The sections of the settings on a phone: every one on the screen, on as many
 * lines as the font needs, and the page no wider for them. */
for (const width of [320, 390]) {
  test(`at ${String(width)}, every section of the settings is on the screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras');
    const tabs = page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link');
    await expect(tabs.first()).toBeVisible();
    expect(await tabs.count()).toBeGreaterThan(4);
    for (const tab of await tabs.all()) await expect(tab).toBeInViewport({ ratio: 1 });
    expect(await sideways(page)).toBe(0);
  });
}
