import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

/* `?scene=extra-cnpg-<page>`: nothing of the Postgres pages goes past their edge, their long names and the lag read included. The filters scroll in their own line on a phone (`list-head.spec.ts`). */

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
        return [...root.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > edge + 0.5).map((e) => `${e.tagName} ${(e.textContent ?? '').slice(0, 20)}`);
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

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and a day of many backups is drawn. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['cnpg', 'cnpg-cluster', 'cnpg-sick', 'cnpg-hourly']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
      await page.locator('[data-cluster-card], [data-member]').first().waitFor();
      const lag = page.locator('[data-lag-read]');
      if ((await lag.count()) > 0) {
        await lag.click();
        await page.locator('[data-lag-replica]').first().waitFor();
      }
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
    });
  }
}

test('a day of 24 backups is a full plate, and the failure among them is seen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=console-extra-cnpg-hourly&welcome=off');
  await page.locator('[data-backup-days] [data-share]').first().waitFor();
  const days = await page.locator('[data-backup-days] ol > li').evaluateAll((all) => all.map((day) => [...day.querySelectorAll('[data-share]')].map((e) => [e.getAttribute('data-level'), Math.round(e.getBoundingClientRect().height)] as const)).filter((day) => day.length > 0));
  expect(days).toContainEqual([['ok', 16]]);
  const failed = days.find((day) => day.length === 2);
  expect(failed?.map(([level]) => level)).toEqual(['bad', 'ok']);
  expect(Math.min(...(failed ?? []).map(([, height]) => height))).toBeGreaterThanOrEqual(3);
  // Each as tall as its share: one failure of 24 is a line, not half the day.
  expect(failed?.[0]?.[1]).toBeLessThanOrEqual(5);
  expect(failed?.[1]?.[1]).toBeGreaterThanOrEqual(9);
});

/** The SQL tab of a table, on its own page and in the window over the cluster's: only a statement's answer scrolls sideways, inside itself. */
for (const width of [320, 390]) {
  for (const scene of ['extra-cnpg-sql', 'extra-cnpg-sql-error', 'console-extra-cnpg-cluster']) {
    test(`at ${String(width)} the SQL tab of ${scene} keeps within the screen`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${scene}&welcome=off`);
      if (scene.startsWith('console-')) {
        await page.getByRole('button', { name: 'Connect' }).click();
        await page.locator('[data-table="public.orders"]').click();
        await page.locator('[data-open-window]').click();
      }
      await page.locator('[data-table-view="sql"]').click();
      const past = () =>
        page.evaluate(() => [...document.querySelectorAll('[data-window-sql], [data-window-sql] *, [role="tablist"], [role="tablist"] ~ *')].filter((e) => e.closest('table') === null && e.getBoundingClientRect().right > innerWidth).map((e) => e.textContent));
      await page.locator('[data-statement]').waitFor();
      expect(await past()).toEqual([]);
      expect(await sideways(page)).toBe(0);
      await page.locator('[data-run]').click();
      await page.locator('[data-sql-result], [data-sql-error]').first().waitFor();
      expect(await past()).toEqual([]);
      expect(await sideways(page)).toBe(0);
    });
  }
}

/** The frame every page draws when its read fails: its message stays in it, whatever address it holds. */
for (const width of [320, 390, 1280]) {
  for (const scene of ['cnpg-failed', 'cnpg-failed-long']) {
    test(`at ${String(width)} in the console, the error of ${scene} is read whole in its frame`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
      const frame = page.getByRole('alert');
      await expect(frame).toContainText(scene === 'cnpg-failed' ? 'in the time it was given' : '/namespaces/shop/clusters/orders": the connection was reset');
      // The words themselves, not the box they are in: a word too long leaves its box as it was.
      const past = await frame.evaluate((e) => {
        const edge = e.getBoundingClientRect().right;
        const words = document.createRange();
        words.selectNodeContents(e);
        return [...words.getClientRects()].filter((r) => r.right > edge).length;
      });
      expect(past).toBe(0);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
    });
  }
}
