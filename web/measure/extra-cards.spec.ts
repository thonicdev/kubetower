import { expect, test, type Page } from '@playwright/test';

import { sideways } from './sideways';

/**
 * The list of Settings › Extra (#939): low tiles from 640 px, rows on a phone,
 * with the 14 extras of the build and a custom one in each state. The
 * scrollbars take their room, as they do on Windows.
 * `EXTRA_CARDS_SHOTS=<dir>` writes the captures.
 */

test.use({ colorScheme: 'dark', launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

const SHOTS = process.env['EXTRA_CARDS_SHOTS'];
const BUILT = '[data-extra-tiles] > [data-extra]';
const CUSTOM = '[data-extra-tiles] > [data-custom-extra]';

async function open(page: Page, width: number, height: number): Promise<void> {
  await page.setViewportSize({ width, height });
  await page.goto('/?scene=settings-extra-list');
  await page.locator('[data-extra-suggested]').waitFor();
  await page.locator(CUSTOM).first().waitFor();
  await page.evaluate(() => document.fonts.ready);
}

/** The tiles with a part cut, over another, or past the edge. */
async function faults(page: Page): Promise<string[]> {
  return page.locator('[data-extra-tiles] > li').evaluateAll((all) =>
    all.flatMap((tile) => {
      const edge = tile.getBoundingClientRect();
      const name = tile.querySelector('[data-extra-about]') as HTMLElement;
      const parts = [...tile.querySelectorAll('button, a, [data-extra-badges] > *')]
        .map((one) => one.getBoundingClientRect())
        .filter((box) => box.width > 0);
      const over = parts.some((a, i) =>
        parts.slice(i + 1).some((b) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5),
      );
      const past = parts.some((box) => box.right > edge.right + 0.5 || box.left < edge.left || box.top < edge.top - 0.5 || box.bottom > edge.bottom + 0.5);
      // A state is whole, and a version too. A custom extra's long name may be cut, and so may the
      // component an extra lacks, a text of any length: both are whole in About.
      const words = tile.querySelector<HTMLElement>('[data-extra-keywords]');
      const cut = (words !== null && words.scrollWidth > words.clientWidth) || [...(tile.hasAttribute('data-extra') ? [name] : []), ...tile.querySelectorAll<HTMLElement>('[data-extra-badges] > :not([data-extra-absent-state]) [data-pill], [data-custom-version-shown]')].some((one) => one.scrollWidth > one.clientWidth);
      return over || past || cut ? [`${name.textContent ?? ''}:${over ? ' over' : ''}${past ? ' past' : ''}${cut ? ' cut' : ''}`] : [];
    }),
  );
}

for (const [width, height, across, tall] of [
  [390, 844, 1, 44],
  [820, 1180, 2, 80],
  [1280, 800, 4, 80],
  [1600, 900, 4, 80],
] as const) {
  test(`the list at ${String(width)}`, async ({ page }) => {
    await open(page, width, height);
    const boxes = await page.locator(BUILT).evaluateAll((all) => all.map((one) => one.getBoundingClientRect().toJSON() as DOMRect));
    expect(boxes).toHaveLength(14);
    expect(boxes.filter((box) => box.top === boxes[0]?.top)).toHaveLength(across);
    const custom = await page.locator(CUSTOM).evaluateAll((all) => all.map((one) => one.getBoundingClientRect().height));
    expect(custom).toHaveLength(5);
    // A row's frame line is within the pixel. On a phone one with a badge has three lines, and its margin.
    for (const height of boxes.map((box) => box.height)) expect(height).toBeLessThanOrEqual(tall + (width < 640 ? 32 : 1));
    // On a phone what a row says keeps off the lines above and below it, a state under the words too.
    if (width < 640) {
      const room = await page.locator(BUILT).evaluateAll((all) =>
        all.map((row) => {
          const box = row.getBoundingClientRect();
          const said = [...row.querySelectorAll('[data-extra-about], [data-extra-keywords], [data-extra-badges] > *')].map((one) => one.getBoundingClientRect()).filter((one) => one.height > 0);
          return Math.min(Math.min(...said.map((one) => one.top)) - box.top, box.bottom - Math.max(...said.map((one) => one.bottom)));
        }),
      );
      expect(Math.min(...room)).toBeGreaterThanOrEqual(4.5);
    }
    // One that says no word keeps no room for them.
    for (const height of custom) expect(Math.abs(height - (width < 640 ? 44 : 64))).toBeLessThanOrEqual(1);
    await expect(page.locator(`${CUSTOM} [data-extra-keywords]`)).toHaveCount(0);
    await expect(page.locator(`${BUILT} [data-extra-keywords]`)).toHaveCount(14);

    // The 14 are on screen without scrolling, on a computer.
    if (width >= 1280) expect(Math.max(...boxes.map((box) => box.bottom))).toBeLessThan(height);

    expect(await sideways(page)).toBeLessThanOrEqual(0);
    // No name of the build's is cut, and nothing in a tile is over another thing or past its edge.
    expect(await faults(page)).toEqual([]);
    // What is under a name starts where the name does.
    const starts = await page.locator('[data-extra-tiles] > li').evaluateAll((all) =>
      all.flatMap((tile) => {
        const left = (tile.querySelector('[data-extra-about]') as HTMLElement).getBoundingClientRect().left;
        const first = [...tile.querySelectorAll('[data-extra-badges] > *')].map((one) => one.getBoundingClientRect()).find((box) => box.width > 0);
        return first === undefined ? [] : [Math.abs(first.left - left)];
      }),
    );
    expect(Math.max(...starts)).toBeLessThanOrEqual(0.5);
    if (SHOTS !== undefined) {
      await page.screenshot({ path: `${SHOTS}/${String(width)}.png` });
      await page.setViewportSize({ width, height: 1900 });
      await page.locator('[data-custom-extras]').screenshot({ path: `${SHOTS}/${String(width)}-custom.png` });
      await page.setViewportSize({ width, height: 800 });
      await page.locator('[data-custom-extra="dns-errors"] [data-extra-about]').click();
      await page.locator('[data-custom-about]').waitFor();
      await page.screenshot({ path: `${SHOTS}/${String(width)}-about-custom.png` });
    }
  });
}

// The narrowest windows: a row grows there rather than cut what it says.
for (const width of [320, 360]) {
  test(`nothing is cut in the list at ${String(width)}`, async ({ page }) => {
    await open(page, width, 800);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    expect(await faults(page)).toEqual([]);
    const low = await page.locator('[data-extra-tiles] > li').evaluateAll((all) => all.map((one) => one.getBoundingClientRect().height));
    expect(Math.min(...low)).toBeGreaterThanOrEqual(43);
    if (SHOTS !== undefined) {
      await page.setViewportSize({ width, height: 1900 });
      await page.screenshot({ path: `${SHOTS}/${String(width)}.png` });
    }
  });
}

// A phone's scrollbar takes no room, a narrow window's does: the words keep one line in both.
for (const width of [350, 360, 375, 390]) {
  for (const bar of ['with', 'without']) {
    test(`at ${String(width)}, ${bar} the room of a scrollbar, the words of each extra are one line, under its buttons`, async ({ page }) => {
      await open(page, width, 800);
      if (bar === 'without') await page.addStyleTag({ content: '* { scrollbar-width: none !important; }' });
      const drawn = await page.locator(BUILT).evaluateAll((all) =>
        all.map((row) => {
          const said = row.querySelector('[data-extra-keywords]') as Element;
          const words = document.createRange();
          words.selectNodeContents(said);
          // Of the line and not of its letters, whose box is a little taller than the line.
          const { top } = said.getBoundingClientRect();
          const over = [...row.querySelectorAll('button:not([data-extra-about]), a')].some((one) => one.getBoundingClientRect().width > 0 && one.getBoundingClientRect().bottom > top + 0.5);
          return `${row.getAttribute('data-extra') ?? ''}: ${String(new Set([...words.getClientRects()].map((one) => Math.round(one.top))).size)} line${over ? ', a button over it' : ''}`;
        }),
      );
      expect(drawn).toHaveLength(14);
      expect(drawn.filter((one) => !one.endsWith(': 1 line'))).toEqual([]);
      expect(await faults(page)).toEqual([]);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    });
  }
}

test('on a phone the row opens About, beside its buttons and its badges', async ({ page }) => {
  await open(page, 390, 1900);
  // Where a press on the row lands: 3 px from its top and its bottom, from the emblem to the buttons.
  const missed = await page.locator('[data-extra-tiles] > li').evaluateAll((all) =>
    all.flatMap((row) => {
      const box = row.getBoundingClientRect();
      const name = row.querySelector('[data-extra-about]') as HTMLElement;
      const right = Math.min(...[...row.querySelectorAll('button, a')].filter((one) => one !== name).map((one) => one.getBoundingClientRect()).filter((one) => one.width > 0).map((one) => one.left), box.right);
      const badges = [...row.querySelectorAll('[data-extra-badges] > *')].map((one) => one.getBoundingClientRect());
      const points = [box.left + 6, right - 6].flatMap((x) => [box.top + 3, box.bottom - 3].map((y) => [x, y] as const));
      const free = points.filter(([x, y]) => !badges.some((one) => x >= one.left && x <= one.right && y >= one.top && y <= one.bottom));
      return free.length > 0 && free.every(([x, y]) => name.contains(document.elementFromPoint(x, y))) ? [] : [name.textContent ?? ''];
    }),
  );
  expect(missed).toEqual([]);
  // What is drawn over the row keeps its own press, and a badge its tooltip.
  const own = await page.locator('[data-extra-tiles] > li').evaluateAll((all) =>
    all.flatMap((row) =>
      [...row.querySelectorAll('button:not([data-extra-about]), a, [data-extra-badges] [title]')]
        .filter((one) => one.getBoundingClientRect().width > 0)
        .filter((one) => {
          const box = one.getBoundingClientRect();
          return !one.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2));
        })
        .map((one) => `${row.querySelector('[data-extra-about]')?.textContent ?? ''}: ${one.getAttribute('title') ?? ''}`),
    ),
  );
  expect(own).toEqual([]);
  await page.locator('[data-extra="dns"]').click({ position: { x: 150, y: 40 } });
  await page.locator('[data-extra-preview="dns"]').waitFor();
});

test('every emblem fits the frame it is drawn in', async ({ page }) => {
  await open(page, 1280, 800);
  const out = await page.locator('[data-extra-tiles] svg[data-emblem]').evaluateAll((all) =>
    (all as SVGSVGElement[]).flatMap((svg) => {
      const [frame, box] = [svg.viewBox.baseVal, svg.getBBox()];
      const fits = box.x >= frame.x && box.y >= frame.y && box.x + box.width <= frame.x + frame.width && box.y + box.height <= frame.y + frame.height;
      // And fills it, one way at least: a frame that is too large draws it small.
      const fills = box.width >= frame.width - 4 || box.height >= frame.height - 4;
      return fits && fills ? [] : [svg.dataset['emblemName'] ?? ''];
    }),
  );
  expect(out).toEqual([]);
});

test('the keyboard opens About from the name, and comes back to it', async ({ page }) => {
  await open(page, 1280, 800);
  const name = page.getByRole('button', { name: 'Kafka Explorer', exact: true });
  await expect(name).toHaveAccessibleDescription('Topics, groups and their lag');
  await name.focus();
  await page.keyboard.press('Enter');
  await page.locator('[data-extra-preview="kafka"]').waitFor();
  await page.keyboard.press('Escape');
  await expect(name).toBeFocused();
});

test('the star is in About on a phone, and on the tile above', async ({ page }) => {
  const star = page.locator('[data-extra="kafka"] [data-extra-favourite]');
  await open(page, 390, 844);
  await expect(star).toBeHidden();
  await page.locator('[data-extra="kafka"] [data-extra-about]').click();
  await expect(page.locator('[role="dialog"] [data-extra-favourite="kafka"]')).toBeVisible();
  await open(page, 820, 1180);
  await expect(star).toBeVisible();
  await page.locator('[data-extra="kafka"] [data-extra-about]').click();
  await expect(page.locator('[role="dialog"] [data-extra-favourite="kafka"]')).toBeHidden();
});
