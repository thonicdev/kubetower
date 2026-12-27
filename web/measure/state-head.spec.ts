import { expect, test } from '@playwright/test';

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
    const wide = await page.evaluate(() => {
      const root = document.scrollingElement as HTMLElement;
      const within = [...document.querySelectorAll('[data-state-head] *')].filter((e) => e.getBoundingClientRect().right > root.clientWidth);
      return { page: root.scrollWidth - root.clientWidth, within: within.length };
    });
    expect(wide).toEqual({ page: 0, within: 0 });
  });
}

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
