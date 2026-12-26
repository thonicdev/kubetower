import { expect, test } from '@playwright/test';

/* `?scene=extra-cnpg-<page>`: nothing of the Postgres pages goes past their edge, their long names and the lag read included. The filters scroll in their own line on a phone (`state-head.spec.ts`). */

test.use({ colorScheme: 'dark' });

for (const width of [320, 390, 820]) {
  for (const scene of ['', '-many', '-partial', '-calm', '-cluster', '-sick']) {
    test(`at ${String(width)} ${scene === '' ? 'list' : scene.slice(1)} draws nothing past the edge`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=extra-cnpg${scene}`);
      await page.locator('[data-cluster-card], [data-member]').first().waitFor();
      const lag = page.locator('[data-lag-read]');
      if ((await lag.count()) > 0) {
        await lag.click();
        await page.locator('[data-lag-replica]').first().waitFor();
      }
      const past = await page.evaluate(() => {
        const root = document.querySelector('[data-cnpg-page], [data-cnpg-cluster]');
        if (root === null) throw new Error('no page');
        const edge = root.getBoundingClientRect().right;
        return [...root.querySelectorAll('*')].filter((e) => e.closest('[data-filters]') === null && e.getBoundingClientRect().right > edge + 0.5).map((e) => `${e.tagName} ${(e.textContent ?? '').slice(0, 20)}`);
      });
      expect(past).toEqual([]);
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    });
  }
}
