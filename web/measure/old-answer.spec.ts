import { expect, test } from '@playwright/test';

/* The mark over each answer kept after a read that failed: its two parts wrap,
 * and nothing of the page is pushed past the narrowest phones. */
const REFRESHED = [
  { scene: 'extra-redis-instance', press: 'Read again', marks: 2 },
  { scene: 'extra-storage', press: 'Refresh', marks: 1 },
  { scene: 'extra-certmanager', press: 'Refresh', marks: 1 },
];

for (const width of [320, 390, 1280]) {
  for (const { scene, press, marks } of REFRESHED) {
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
      await expect(mark).toHaveCount(marks);
      const past = await mark.evaluateAll((all) =>
        all.flatMap((e) => {
          const edge = (e.parentElement as Element).getBoundingClientRect().right;
          return [e, ...e.querySelectorAll('*')].filter((x) => x.getBoundingClientRect().right > edge + 0.5 || x.scrollWidth > x.clientWidth + 1 && x.clientWidth > 0).map((x) => x.textContent);
        }),
      );
      expect(past).toEqual([]);
    });
  }
}
