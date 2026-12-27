import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Welcome and What's new (#80, #107)                                         */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=console-whats-new-<state>` (`whatsnew.fixture.ts`): a first visit, an
 * upgrade across two releases, a release with nothing notable, and a desktop
 * whose preferences never answered, What's new opened again from Settings ›
 * Infos and not kept. At each width, in the dark theme:
 *
 * - the dialog is drawn, as the state it is for;
 * - the page draws no sideways scroll, and the dialog lies inside the window;
 * - every line of it (a card, a highlight, the closing button) lies inside the
 *   dialog's box.
 *
 * The console draws no dialog under automation (`navigator.webdriver`), so
 * each page is told it is not automated, as a person's browser says.
 */

test.use({ colorScheme: 'dark' });

async function open(page: Page, scene: string, width: number): Promise<void> {
  await page.setViewportSize({ width, height: 844 });
  await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
  await page.goto(`/?scene=${scene}`);
  await page.waitForSelector('#root > *');
}

/** Where the dialog and each of its lines sit, against the window. */
async function measure(page: Page): Promise<{
  scroll: number;
  client: number;
  dialog: { left: number; right: number };
  outside: string[];
}> {
  return page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]');
    if (dialog === null) throw new Error('no dialog');
    const box = dialog.getBoundingClientRect();
    const lines = [
      ...dialog.querySelectorAll<HTMLElement>('[data-whats-new-card], [data-highlight], [data-whats-new-done], [data-whats-new-failed], [data-whats-new-changelog]'),
    ];
    const outside = lines
      .filter((line) => {
        const r = line.getBoundingClientRect();
        return r.left < box.left - 0.5 || r.right > box.right + 0.5 || r.width === 0;
      })
      .map((line) => (line.textContent ?? '').trim());
    return { scroll: doc.scrollWidth, client: doc.clientWidth, dialog: { left: box.left, right: box.right }, outside };
  });
}

function inside(reading: Awaited<ReturnType<typeof measure>>, width: number): void {
  expect(reading.scroll, 'the page scrolls sideways').toBe(reading.client);
  expect(reading.dialog.left, 'the dialog starts left of the window').toBeGreaterThanOrEqual(0);
  expect(reading.dialog.right, 'the dialog ends past the window').toBeLessThanOrEqual(width + 0.5);
  expect(reading.outside, 'a line of the dialog lies outside it').toEqual([]);
}

for (const width of [1280, 420, 390]) {
  test(`Settings › Infos opens on the newest release, each other one press away, at ${String(width)}px (#446)`, async ({ page }) => {
    await open(page, 'console-whats-new-failed', width);
    await page.locator('[data-whats-new-open]').click();
    await page.waitForSelector('[role="dialog"] [data-whats-new="news"]');
    await expect(page.locator('[data-whats-new-release]')).toHaveAttribute('data-whats-new-release', '0.3.0');
    expect(await page.$$eval('[data-whats-new-pick]', (all) => all.map((one) => one.getAttribute('data-whats-new-pick')))).toEqual(['0.2.0', '0.3.0']);
    inside(await measure(page), width);
  });

  test(`welcome draws its cards inside the dialog, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-welcome', width);
    await page.waitForSelector('[role="dialog"] [data-whats-new="welcome"]');
    await expect(page.locator('[data-whats-new-card]')).toHaveCount(6);
    await expect(page.locator('[data-whats-new-done]')).toHaveText('Get started');
    inside(await measure(page), width);
  });

  test(`what's new draws a release, a new extra first, then the one before, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-news', width);
    await page.waitForSelector('[role="dialog"] [data-whats-new="news"]');
    await expect(page.locator('[data-whats-new-release="0.3.0"] [data-highlight]').first()).toHaveAttribute('data-highlight-extra', 'storage');
    await expect(page.locator('[data-highlight]')).toHaveCount(5);
    await expect(page.locator('[data-whats-new-changelog]')).toHaveCount(1);
    inside(await measure(page), width);
    await page.locator('[data-whats-new-pick="0.2.0"]').click();
    await expect(page.locator('[data-whats-new-release]')).toHaveAttribute('data-whats-new-release', '0.2.0');
    await expect(page.locator('[data-highlight]')).toHaveCount(2);
    inside(await measure(page), width);
  });

  test(`a release with nothing notable draws the cards, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-tour', width);
    await page.waitForSelector('[role="dialog"] [data-whats-new="tour"]');
    await expect(page.locator('[data-whats-new-card]')).toHaveCount(6);
    inside(await measure(page), width);
  });

  test(`what's new comes back saying it was not saved, its preferences unread, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-failed', width);
    await page.locator('[data-whats-new-open]').click();
    await page.waitForSelector('[role="dialog"] [data-whats-new="news"]');
    await page.locator('[data-whats-new-done]').click();
    await expect(page.locator('[role="dialog"] [data-whats-new-failed]')).toHaveText('Not saved');
    inside(await measure(page), width);
  });

  test(`every release of the real changelog holds in the dialog, the picked one in view, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-real-all', width);
    await expect(page.locator('[data-whats-new-done]')).toBeFocused();
    const picks = await page.locator('[data-whats-new-pick]').count();
    expect(picks).toBeGreaterThan(10);
    await page.locator('[data-whats-new-pick][aria-selected="true"]').focus();
    for (let i = 0; i < picks; i += 1) {
      const row = await page.locator('[data-whats-new-row]').boundingBox();
      const pick = await page.locator('[data-whats-new-pick]:focus').boundingBox();
      if (row === null || pick === null) throw new Error('no release has the focus');
      expect(pick.x).toBeGreaterThanOrEqual(row.x - 0.5);
      expect(pick.x + pick.width).toBeLessThanOrEqual(row.x + row.width + 0.5);
      inside(await measure(page), width);
      await page.keyboard.press('ArrowLeft');
    }
  });
}

/**
 * The two buttons and what is above them stay in place from one release to the
 * next, the longest to the shortest: pressed again and again at one point, a
 * button goes on to the next release and never meets the veil, which would
 * close the dialog and count the release as seen.
 */
for (const [width, height] of [[390, 844], [820, 1180], [1280, 844], [844, 390]] as const) {
  test(`pressed again at the same point, the button goes on and the dialog stays, at ${String(width)}x${String(height)}`, async ({ page }) => {
    await open(page, 'console-whats-new-real-all', width);
    await page.setViewportSize({ width, height });
    await expect(page.locator('[data-whats-new-done]')).toBeFocused();
    const versions = (await page.$$eval('[data-whats-new-pick]', (all) => all.map((one) => one.getAttribute('data-whats-new-pick')))).reverse();
    expect(versions.length).toBeGreaterThan(10);
    const places = () =>
      page.evaluate(() =>
        ['[role="dialog"] h2', '[data-whats-new-row]', 'button[aria-label^="Older release"]', 'button[aria-label^="Newer release"]'].map((which) => {
          const r = document.querySelector(which)?.getBoundingClientRect();
          return r === undefined ? undefined : [Math.round(r.x), Math.round(r.y)];
        }),
      );
    const before = await places();
    const heights = new Set<number>();
    for (const [label, order] of [['Older release', versions], ['Newer release', [...versions].reverse()]] as const) {
      const button = await page.locator(`button[aria-label^="${label}"]`).boundingBox();
      if (button === null) throw new Error(`no button ${label}`);
      for (const version of order) {
        await expect(page.locator('[data-whats-new-release]')).toHaveAttribute('data-whats-new-release', version ?? '');
        expect(await places(), `${label}, on ${version ?? ''}`).toEqual(before);
        heights.add(Math.round((await page.locator('[role="dialog"]').boundingBox())?.height ?? 0));
        // The last press is on a button that leads nowhere: it closes nothing either.
        await page.mouse.click(button.x + button.width / 2, button.y + button.height / 2);
      }
    }
    await expect(page.locator('[role="dialog"]')).toBeVisible();
    // Not the proof of nothing: the releases are of several heights where the window has room for them.
    if (height > 500) expect(heights.size).toBeGreaterThan(1);
  });
}

test('the picked release stays in view when the window gets narrower', async ({ page }) => {
  await open(page, 'console-whats-new-real-all', 1280);
  await expect(page.locator('[data-whats-new-done]')).toBeFocused();
  const picked = page.locator('[data-whats-new-pick][aria-selected="true"]');
  await page.locator('[data-whats-new-pick]').nth(4).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(async () => {
      const [row, pick] = [await page.locator('[data-whats-new-row]').boundingBox(), await picked.boundingBox()];
      return row !== null && pick !== null && pick.x >= row.x - 0.5 && pick.x + pick.width <= row.x + row.width + 0.5;
    })
    .toBe(true);
});

test('an extra reached with Tab is whole between the head and the buttons, on a small phone', async ({ page }) => {
  await open(page, 'console-whats-new-real-next', 320);
  await page.setViewportSize({ width: 320, height: 568 });
  await expect(page.locator('[data-whats-new-done]')).toBeFocused();
  const tiles = page.locator('[data-highlight-extra] a');
  const count = await tiles.count();
  expect(count).toBeGreaterThan(1);
  await page.locator('[data-whats-new-pick][aria-selected="true"]').focus();
  const reached = new Set<number>();
  // Forward through every stop, then back: a tile comes from below, then from above.
  for (const key of ['Tab', 'Shift+Tab']) {
    for (let press = 0; press < count + 6; press++) {
      await page.keyboard.press(key);
      for (let i = 0; i < count; i++) {
        if (!(await tiles.nth(i).evaluate((e) => e === document.activeElement))) continue;
        reached.add(i);
        const [head, tile, done] = [await page.locator('[data-whats-new-head]').boundingBox(), await tiles.nth(i).boundingBox(), await page.locator('[data-whats-new-done]').boundingBox()];
        if (head === null || tile === null || done === null) throw new Error('not drawn');
        expect(tile.y, `${key}: under the head`).toBeGreaterThanOrEqual(head.y + head.height - 0.5);
        expect(tile.y + tile.height, `${key}: over the buttons`).toBeLessThanOrEqual(done.y + 0.5);
      }
    }
  }
  expect(reached.size).toBe(count);
});

test('an extra that is on opens on its page, and the dialog closes', async ({ page }) => {
  await open(page, 'console-whats-new-real-on', 1280);
  const tile = page.locator('[data-highlight-extra="kafka"] a');
  await expect(tile).toHaveAttribute('href', /\/x\/kafka$/);
  await tile.click();
  await expect(page.locator('[data-kafka-page]')).toBeVisible();
  await expect(page.locator('[data-highlight-extra]')).toHaveCount(0);
});
