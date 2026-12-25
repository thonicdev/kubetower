import { expect, test } from '@playwright/test';

/* The mark over an answer kept after a read that failed: its two parts wrap,
 * and nothing of the page is pushed past the narrowest phones. */
const REFRESHED = [
  { scene: 'extra-redis-instance', press: 'Read again' },
  { scene: 'extra-storage', press: 'Refresh' },
  { scene: 'extra-certmanager', press: 'Refresh' },
];

for (const width of [320, 390, 1280]) {
  for (const { scene, press } of REFRESHED) {
    test(`at ${String(width)} ${scene} says its answer is old within the page`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${scene}`);
      const button = page.getByRole('button', { name: press, exact: true });
      await button.waitFor();
      await page.evaluate(() => {
        const body = JSON.stringify({ code: 'unreachable', message: 'cart-redis-master.shop.svc.cluster.local:6379 did not answer within the time this console gives it.' });
        window.fetch = () => Promise.resolve(new Response(body, { status: 502, headers: { 'Content-Type': 'application/json' } }));
      });
      await button.click();
      const mark = page.locator('[data-stale]');
      await mark.waitFor();
      const past = await mark.evaluate((e) => {
        const edge = (e.parentElement as Element).getBoundingClientRect().right;
        return [e, ...e.querySelectorAll('*')].filter((x) => x.getBoundingClientRect().right > edge + 0.5 || x.scrollWidth > x.clientWidth + 1 && x.clientWidth > 0).map((x) => x.textContent);
      });
      expect(past).toEqual([]);
    });
  }
}
