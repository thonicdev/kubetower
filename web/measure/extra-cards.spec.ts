import { expect, test, type Page } from '@playwright/test';

/**
 * The cards of Settings › Extra: two to a line on a phone, every badge of a
 * card on the line of the first, and a custom extra's version whole.
 */

/** How far each badge of a row's first line sits from the first one, in px. */
async function drift(page: Page): Promise<number[]> {
  return page.locator('[data-extra-badges]').evaluateAll((rows) =>
    rows.flatMap((row) => {
      const all = [...row.querySelectorAll('[data-pill], [data-extra-suggested]')].map((one) => one.getBoundingClientRect());
      const first = all[0];
      if (first === undefined) return [];
      const middle = (box: DOMRect) => box.top + box.height / 2;
      return all.filter((box) => box.top < first.bottom).map((box) => Math.abs(middle(box) - middle(first)));
    }),
  );
}

for (const width of [390, 820, 1280]) {
  test(`the badges of a card are on one line at ${String(width)}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=settings-extra-suggested');
    await page.locator('[data-extra-suggested]').first().waitFor();
    const off = await drift(page);
    expect(off.length).toBeGreaterThan(0);
    expect(Math.max(...off)).toBeLessThanOrEqual(0.5);
  });
}

test('the cards are two to a line at 390', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=settings-extra');
  const cards = page.locator('[data-extras] [data-extra]');
  await cards.first().waitFor();
  const [first, second] = await cards.evaluateAll((all) => all.slice(0, 2).map((one) => one.getBoundingClientRect().top));
  expect(second).toBe(first);
});

for (const width of [320, 390]) {
  test(`a custom extra's version is whole at ${String(width)}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=custom-extras');
    const shown = page.locator('[data-custom-version-shown]');
    await shown.first().waitFor();
    const cut = await shown.evaluateAll((all) =>
      all.map((one) => {
        const line = one.parentElement as HTMLElement;
        return { by: one.scrollWidth - one.clientWidth, past: one.getBoundingClientRect().right - line.getBoundingClientRect().right };
      }),
    );
    expect(cut.length).toBeGreaterThan(0);
    for (const one of cut) {
      expect(one.by).toBeLessThanOrEqual(0);
      expect(one.past).toBeLessThanOrEqual(0.5);
    }
  });
}
