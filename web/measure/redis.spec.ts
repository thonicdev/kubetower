import { expect, test } from '@playwright/test';
import { px, show } from './layoutkit';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

/* -------------------------------------------------------------------------- */
/* The Redis viewer's hash table: a long field name is one line, ≤ 40 %       */
/* -------------------------------------------------------------------------- */

// The scene's first field, spelt as `main.tsx` spells it: the spec runs in
// Node and cannot import the harness, which draws.
const LONG_FIELD = `${'session-attribute-with-a-very-long-name-'.repeat(8)}end`;

/** The cap the panel sets, and what the cell's padding may add to it. */
const SHARE = 0.4;
const TOLERANCE = 16;

test('a hash field far longer than the table is one line within about 40 % of it, whole in its title, at 1440px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await show(page, 'redis-hash');
  await page.getByRole('button', { name: /session:1/ }).click();
  await page.waitForSelector('[data-entries="hash"] [data-field]');

  const reading = await page.evaluate(() => {
    const table = document.querySelector('[data-entries="hash"]');
    const field = document.querySelector('[data-entries="hash"] [data-field]');
    if (!(table instanceof HTMLElement) || !(field instanceof HTMLElement)) throw new Error('no hash table');
    const cell = field.closest('td');
    const value = cell?.nextElementSibling;
    if (!(cell instanceof HTMLElement) || !(value instanceof HTMLElement)) throw new Error('no cells');
    const style = getComputedStyle(field);
    return {
      table: table.getBoundingClientRect().width,
      cell: cell.getBoundingClientRect().width,
      value: value.getBoundingClientRect().width,
      fieldHeight: field.getBoundingClientRect().height,
      lineHeight: Number.parseFloat(style.lineHeight),
      cut: field.scrollWidth > field.clientWidth,
      ellipsis: style.textOverflow,
      title: field.getAttribute('title'),
    };
  });

  expect(reading.fieldHeight, `the field is ${px(reading.fieldHeight)} tall where one line is ${px(reading.lineHeight)}`).toBeLessThanOrEqual(
    reading.lineHeight + 1,
  );
  expect(
    reading.cell,
    `the field cell is ${px(reading.cell)} of a ${px(reading.table)} table: more than ${String(SHARE * 100)} % and ${String(TOLERANCE)}px`,
  ).toBeLessThanOrEqual(reading.table * SHARE + TOLERANCE);
  // Capped, not collapsed: a name this long takes the whole cap.
  expect(reading.cell, `the field cell is ${px(reading.cell)}, far under its cap`).toBeGreaterThanOrEqual(reading.table * SHARE - TOLERANCE);
  expect(reading.value, `the value keeps ${px(reading.value)}, under half the table`).toBeGreaterThanOrEqual(reading.table * 0.45);
  expect(reading.cut, 'the name is cut, not drawn whole past its cell').toBe(true);
  expect(reading.ellipsis).toBe('ellipsis');
  expect(reading.title).toBe(LONG_FIELD);
  expect(await sideways(page), 'the page scrolls sideways').toBeLessThanOrEqual(0);
});

test('the scene answers all its page asks for, and any other request is a miss', async ({ page }) => {
  await show(page, 'redis-hash');
  await page.getByRole('button', { name: /session:1/ }).click();
  await page.waitForSelector('[data-entries="hash"] [data-field]');
  const misses = (): Promise<string[]> => page.evaluate(() => (window as { __fixtureMisses?: string[] }).__fixtureMisses ?? []);
  expect(await misses()).toEqual([]);

  const asked = await page.evaluate(() => Promise.all(['/api/none', '/x/demo/redis/none'].map(async (path) => (await fetch(path)).status)));
  expect(asked).toEqual([404, 404]);
  expect(await misses()).toEqual(['GET /api/none', 'GET /x/demo/redis/none']);
});

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['extra-redis', 'extra-redis-odd', 'extra-redis-instance']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}

for (const [what, hasTouch, side] of [['a mouse', false, 32], ['a finger', true, 44]] as const) {
  test.describe(`the way back, to ${what}`, () => {
    test.use({ hasTouch, viewport: { width: 390, height: 844 } });

    test(`is ${String(side)}px a side and draws its arrow`, async ({ page }) => {
      await show(page, 'redis-hash');
      const back = page.locator('[data-back]');
      await back.waitFor();
      const box = await back.boundingBox();
      expect([Math.round(box?.width ?? 0), Math.round(box?.height ?? 0)]).toEqual([side, side]);
      // An icon whose sheet is not in the page keeps its box and draws nothing.
      const drawn = await back.locator('use').evaluate((use) => document.querySelector(use.getAttribute('href') ?? '#none') !== null);
      expect(drawn, 'the arrow has no drawing').toBe(true);
    });
  });
}
