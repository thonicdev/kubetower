import { expect, test } from '@playwright/test';

/* The policies, whose names and categories may be long, have no column to scroll to from 1024 px. */
for (const width of [1024, 1280]) {
  for (const scene of ['extra-security-policies', 'extra-security-policies-many', 'extra-security-large-policies']) {
    test(`at ${String(width)}, the policies of ${scene} are not wider than their frame`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      const table = page.locator('main [data-policy-table]');
      await table.waitFor();
      await page.waitForLoadState('networkidle');
      // A name and a category as long as Kyverno's own, whatever the scene holds.
      await table.locator('tbody tr').first().evaluate((row) => {
        const cells = [...row.querySelectorAll('td')];
        const name = cells[1]?.querySelector('a');
        if (name != null) name.textContent = 'restrict-binding-system-groups-and-service-accounts';
        if (cells[3] !== undefined) cells[3].textContent = 'Pod Security Standards (Restricted) in ValidatingAdmissionPolicy';
      });
      expect(await table.evaluate((e) => (e.parentElement?.scrollWidth ?? 0) - (e.parentElement?.clientWidth ?? 0))).toBe(0);
    });
  }
}
