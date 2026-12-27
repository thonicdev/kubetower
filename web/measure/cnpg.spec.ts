import { expect, test } from '@playwright/test';

/* `?scene=extra-cnpg-<page>`: nothing of the Postgres pages goes past their edge, their long names and the lag read included. The filters scroll in their own line on a phone (`state-head.spec.ts`). */

test.use({ colorScheme: 'dark' });

for (const width of [320, 390, 820]) {
  for (const scene of ['', '-many', '-wrong', '-large', '-partial', '-calm', '-cluster', '-sick']) {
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

/** A line with several things wrong says each of them, and none is cut. */
for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)} a line says all that is wrong with its cluster`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=extra-cnpg-wrong');
    const wrong = page.locator('[data-wrong]');
    await wrong.first().waitFor();
    const said = await wrong.evaluateAll((all) =>
      all.map((e) => {
        const box = e.parentElement?.getBoundingClientRect();
        const cut = [...e.getClientRects()].some((r) => box === undefined || r.right > box.right + 0.5 || r.bottom > box.bottom + 0.5);
        return [e.textContent, cut];
      }),
    );
    expect(said.length).toBeGreaterThan(10);
    for (const [text, cut] of said) {
      expect(text).toMatch(/archive failing · backup .* · certs /);
      expect(cut, String(text)).toBe(false);
    }
  });

  test(`at ${String(width)} a cluster of eleven instances holds in its card`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=extra-cnpg-large');
    const cards = page.locator('[data-cluster-card]');
    await cards.first().waitFor();
    await expect(cards).toHaveCount(2);
    const out = await cards.evaluateAll((all) =>
      all.flatMap((card) => {
        const box = card.getBoundingClientRect();
        return [...card.querySelectorAll('[data-iso], [data-left-out]')].map((e) => e.getBoundingClientRect()).filter((r) => r.top < box.top || r.bottom > box.bottom || r.left < box.left || r.right > box.right).length;
      }),
    );
    expect(out).toEqual([0, 0]);
    await expect(page.locator('[data-left-out="3"]')).toHaveCount(2);
  });
}

test("a failed backup's error is read whole on a phone, with no tooltip to reach", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=extra-cnpg-cluster');
  const error = page.locator('[data-backups]').getByText('upload of the base backup failed: connection reset by peer');
  await expect(error).toBeVisible();
  const cut = await page.locator('[data-backups] li > *').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow !== 'visible').map((e) => e.textContent));
  expect(cut).toEqual([]);
});
