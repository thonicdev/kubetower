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
  test(`Settings › Infos opens every release, newest first, at ${String(width)}px (#446)`, async ({ page }) => {
    await open(page, 'console-whats-new-failed', width);
    await page.locator('[data-whats-new-open]').click();
    await page.waitForSelector('[role="dialog"] [data-whats-new="news"]');
    await expect(page.locator('[data-whats-new-release]')).toHaveCount(2);
    expect(await page.$$eval('[data-whats-new-release]', (all) => all.map((one) => one.getAttribute('data-whats-new-release')))).toEqual([
      '0.3.0',
      '0.2.0',
    ]);
    inside(await measure(page), width);
  });

  test(`welcome draws its cards inside the dialog, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-welcome', width);
    await page.waitForSelector('[role="dialog"] [data-whats-new="welcome"]');
    await expect(page.locator('[data-whats-new-card]')).toHaveCount(6);
    await expect(page.locator('[data-whats-new-done]')).toHaveText('Get started');
    inside(await measure(page), width);
  });

  test(`what's new lists both releases, a new extra first, at ${String(width)}px`, async ({ page }) => {
    await open(page, 'console-whats-new-news', width);
    await page.waitForSelector('[role="dialog"] [data-whats-new="news"]');
    await expect(page.locator('[data-whats-new-release]')).toHaveCount(2);
    await expect(page.locator('[data-whats-new-release="0.3.0"] [data-highlight]').first()).toHaveAttribute('data-highlight-extra', 'storage');
    await expect(page.locator('[data-highlight]')).toHaveCount(7);
    await expect(page.locator('[data-whats-new-changelog]')).toHaveCount(1);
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
}
