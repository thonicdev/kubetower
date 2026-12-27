import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/**
 * `?scene=state-head`: the head of an extra's page with names of one word,
 * longer than a phone is wide. Nothing is wider than the page, the focus stays
 * on it when the chip that has it goes, and a link is drawn in the blue of text
 * by the stylesheet as it is built, not as `theme.css` is written.
 */

for (const width of [320, 390, 820, 1280]) {
  test(`the head of a page holds in ${String(width)} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=state-head');
    const head = page.locator('[data-state-head]');
    await head.waitFor();
    const within = await page.evaluate(() => {
      const root = document.scrollingElement as HTMLElement;
      const past = [...document.querySelectorAll('[data-state-head] *')].filter((e) => e.closest('[data-filters] > li') === null && e.getBoundingClientRect().right > root.clientWidth);
      return past.length;
    });
    expect(within).toBe(0);
    expect(await sideways(page)).toBe(0);
  });
}

test('on a phone the filters are one line that shows it holds more, and the keyboard reaches the last', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=extra-cnpg');
  const chips = page.locator('[data-filters] [data-part]');
  await chips.first().waitFor();
  const tops = await chips.evaluateAll((all) => [...new Set(all.map((e) => Math.round(e.getBoundingClientRect().top)))]);
  expect(tops).toHaveLength(1);
  await expect(page.locator('[data-more="after"]')).toHaveCount(1);
  await expect(page.locator('[data-more="after"] svg')).toBeInViewport({ ratio: 1 });
  await expect(page.locator('[data-more="before"]')).toHaveCount(0);
  await chips.first().focus();
  for (let i = 1; i < (await chips.count()); i++) await page.keyboard.press('Tab');
  await expect(chips.last()).toBeFocused();
  await expect(chips.last()).toBeInViewport({ ratio: 1 });
  await expect(page.locator('[data-more="before"]')).toHaveCount(1);
});

test('a filter reached from the keyboard is whole, at any width of a phone', async ({ page }) => {
  await page.goto('/?scene=extra-cnpg');
  const chips = page.locator('[data-filters] [data-part]');
  for (let width = 330; width <= 430; width += 10) {
    await page.setViewportSize({ width, height: 844 });
    await page.locator('[data-filters]').evaluate((e) => {
      e.scrollLeft = 0;
    });
    await chips.first().focus();
    for (let i = 1; i < (await chips.count()); i++) await page.keyboard.press('Tab');
    await expect(chips.last(), String(width)).toBeFocused();
    await expect(chips.last(), String(width)).toBeInViewport({ ratio: 1 });
  }
});

test('the focus ring of the first and of the last filter is whole on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=extra-cnpg');
  const line = page.locator('[data-filters]');
  const chips = line.locator('[data-part]');
  await chips.first().waitFor();
  for (const chip of [chips.first(), chips.last()]) {
    await chip.focus();
    // The ring is 2 px, 2 px away; the line scrolls by whole pixels, so half of one may be missing.
    const room = await chip.evaluate((e) => {
      const [box, on] = [e.closest('[data-filters]')?.getBoundingClientRect(), e.getBoundingClientRect()];
      return box === undefined ? -1 : Math.min(on.left - box.left, box.right - on.right, on.top - box.top, box.bottom - on.bottom);
    });
    expect(room).toBeGreaterThanOrEqual(3.5);
  }
});

test('the filter an address picks is in view on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=extra-cnpg');
  const certs = page.locator('[data-part="certs"]');
  await certs.click();
  await expect(certs).toHaveAttribute('aria-pressed', 'true');
  await page.locator('[data-filters]').evaluate((e) => (e.scrollLeft = 0));
  await certs.click();
  await expect(certs).toHaveAttribute('aria-pressed', 'false');
  await certs.click();
  await expect(page.locator('[data-part="certs"][aria-pressed="true"]')).toBeInViewport({ ratio: 1 });
});

test('no press on a filter is lost, however fast the next one follows', async ({ page }) => {
  await page.goto('/?scene=extra-cnpg');
  const certs = page.locator('[data-part="certs"]');
  // In one go: nothing is drawn between two of them.
  const press = (times: number) =>
    certs.evaluate((e, n) => {
      for (let i = 0; i < n; i++) (e as HTMLElement).click();
    }, times);
  await press(3);
  await expect(certs).toHaveAttribute('aria-pressed', 'true');
  await press(1);
  await expect(certs).toHaveAttribute('aria-pressed', 'false');
  await press(2);
  // The address settles before it is read: a third press would leave it on.
  await page.waitForTimeout(300);
  await expect(certs).toHaveAttribute('aria-pressed', 'false');
});

test('above a phone the filters take the lines they need', async ({ page }) => {
  await page.setViewportSize({ width: 820, height: 900 });
  await page.goto('/?scene=extra-cnpg');
  await page.locator('[data-part]').first().waitFor();
  await expect(page.locator('[data-more]')).toHaveCount(0);
  expect(await page.locator('[data-filters]').evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0);
});

test('the focus stays on the head when the chip that has it goes', async ({ page }) => {
  await page.goto('/?scene=state-head');
  await page.locator('[data-part="archiving"]').focus();
  // The one after it takes its place.
  const keys = await page.locator('[data-part]').evaluateAll((all) => all.map((e) => String(e.getAttribute('data-part'))));
  const next = keys[keys.indexOf('archiving') + 1];
  expect(next).toBeDefined();
  await page.keyboard.press('Enter');
  await expect(page.locator('[data-part="archiving"]')).toHaveCount(0);
  await expect(page.locator(`[data-part="${String(next)}"]`)).toBeFocused();
});

test('a chip says its state, its count and its name', async ({ page }) => {
  await page.goto('/?scene=state-head');
  await expect(page.locator('[data-part="paused"]')).toHaveAccessibleName('Off 2 Paused');
});

test("a link is drawn in the text's blue", async ({ page }) => {
  await page.goto('/?scene=state-head');
  await expect(page.locator('[data-link]')).toHaveCSS('color', 'rgb(110, 160, 255)');
});
