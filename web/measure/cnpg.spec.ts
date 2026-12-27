import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* `?scene=extra-cnpg-<page>`: nothing of the Postgres pages goes past their edge, their long names and the lag read included. The filters scroll in their own line on a phone (`state-head.spec.ts`). */

test.use({ colorScheme: 'dark' });

for (const width of [320, 390, 820]) {
  for (const scene of ['', '-one', '-two', '-five', '-forty', '-many', '-wrong', '-large', '-partial', '-calm', '-cluster', '-sick']) {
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
      expect(await sideways(page)).toBe(0);
    });
  }
}

/** A tile with several things wrong says each of them, and none is cut. */
for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)} a tile says all that is wrong with its cluster`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=extra-cnpg-wrong');
    const cards = page.locator('[data-cluster-card^="reports/"]');
    await cards.first().waitFor();
    const said = await cards.evaluateAll((all) =>
      all.map((e) => {
        const box = e.getBoundingClientRect();
        const cut = [...e.querySelectorAll('[data-tower], [data-troubles] *, [data-facts] *')].some((x) => [...x.getClientRects()].some((q) => q.right > box.right + 0.5 || q.bottom > box.bottom + 0.5));
        return [e.textContent, cut] as const;
      }),
    );
    expect(said.length).toBeGreaterThan(10);
    for (const [text, cut] of said) {
      expect(text).toMatch(/WAL archive failing.*Certs .*backup /);
      expect(cut, text).toBe(false);
    }
  });
}

/** What the list is worth: five healthy clusters in a line or two, four tiles at least in a line from 1280 px. */
for (const [width, columns, high] of [
  [390, 1, 520],
  [820, 3, 200],
  [1280, 4, 200],
  [1600, 5, 100],
] as const) {
  test(`at ${String(width)} five clusters take ${String(columns)} in a line, all of one size`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-cnpg-five&welcome=off');
    const cards = page.locator('[data-cluster-card]');
    await expect(cards).toHaveCount(5);
    const boxes = await cards.evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect));
    expect(boxes.filter((b) => b.top === boxes[0]?.top)).toHaveLength(columns);
    expect(new Set(boxes.map((b) => `${b.width.toFixed(1)}x${b.height.toFixed(1)}`)).size).toBe(1);
    expect((boxes.at(-1)?.bottom ?? 0) - (boxes[0]?.top ?? 0)).toBeLessThan(high);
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

/** What the page is worth: its instances are lines, and none of what is said of them is cut. */
for (const [width, high] of [
  [390, 90],
  [820, 60],
  [1280, 48],
] as const) {
  test(`at ${String(width)} an instance is a line, nothing of it cut`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-cnpg-cluster&welcome=off');
    const rows = page.locator('[data-member]');
    await expect(rows).toHaveCount(3);
    for (const r of await rows.evaluateAll((all) => all.map((e) => [e.getBoundingClientRect().height, [...e.querySelectorAll('*')].filter((x) => x.scrollWidth > x.clientWidth + 1 && getComputedStyle(x).overflow !== 'visible').length] as const))) {
      expect(r[0]).toBeLessThan(high);
      expect(r[1]).toBe(0);
    }
  });
}
