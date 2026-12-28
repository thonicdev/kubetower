import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/**
 * `?scene=list-head`: the head of an extra's page with names of one word,
 * longer than a phone is wide. Nothing is wider than the page, the focus stays
 * on it when the chip that has it goes, and a link is drawn in the blue of text
 * by the stylesheet as it is built, not as `theme.css` is written.
 */

for (const width of [320, 390, 820, 1280]) {
  test(`the head of a page holds in ${String(width)} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=list-head');
    const head = page.locator('[data-list-head]');
    await head.waitFor();
    const within = await page.evaluate(() => {
      const root = document.scrollingElement as HTMLElement;
      const past = [...document.querySelectorAll('[data-list-head] *')].filter((e) => e.getBoundingClientRect().right > root.clientWidth);
      return past.length;
    });
    expect(within).toBe(0);
    expect(await sideways(page)).toBe(0);
  });
}

for (const width of [320, 390]) {
  test(`at ${String(width)} every filter is whole on the page, with nothing to scroll`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    for (const scene of ['extra-cnpg', 'extra-kafka', 'list-head']) {
      await page.goto(`/?scene=${scene}`);
      const chips = page.locator('[data-filters] button');
      await chips.first().waitFor();
      const faults = await page.locator('[data-filters]').evaluate((line) => {
        const edge = (document.scrollingElement as HTMLElement).clientWidth;
        const boxes = [...line.querySelectorAll('button')].map((e) => ({ e, box: e.getBoundingClientRect() }));
        const over = (a: DOMRect, b: DOMRect) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5;
        return [
          ...(line.scrollWidth > line.clientWidth ? ['scrolls'] : []),
          ...boxes.filter(({ e, box }) => box.left < 0 || box.right > edge || e.scrollWidth > e.clientWidth).map(({ e }) => `cut: ${e.textContent ?? ''}`),
          ...boxes.filter(({ box }, n) => boxes.slice(n + 1).some((o) => over(box, o.box))).map(({ e }) => `over: ${e.textContent ?? ''}`),
        ];
      });
      expect(faults, scene).toEqual([]);
    }
  });
}

test.describe('under a finger', () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
  test('a filter is 44 px high', async ({ page }) => {
    await page.goto('/?scene=extra-cnpg');
    const chips = page.locator('[data-filters] button');
    await chips.first().waitFor();
    expect(await chips.evaluateAll((all) => Math.min(...all.map((e) => e.getBoundingClientRect().height)))).toBeGreaterThanOrEqual(44);
  });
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

test('the focus stays on the head when the chip that has it goes', async ({ page }) => {
  await page.goto('/?scene=list-head');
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
  await page.goto('/?scene=list-head');
  await expect(page.locator('[data-part="paused"]')).toHaveAccessibleName('Off 2 Paused');
});

test("a link is drawn in the text's blue", async ({ page }) => {
  await page.goto('/?scene=list-head');
  await expect(page.locator('[data-link]')).toHaveCSS('color', 'rgb(110, 160, 255)');
});
