import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';
import { touchFaults } from './touch';

test.use({ hasTouch: true });

for (const scene of ['extra-kubeadjust', 'extra-kubeadjust-many']) phoneList({ scene, rows: '[data-namespace-card]', small: '[data-name] a', adds: /^(of|finding)$/ });

/** "none set" is a word for a figure: as low as one. */
for (const width of [320, 390]) {
  test(`at ${String(width)}, a namespace with no request says so on one line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubeadjust-many&welcome=off');
    const ratios = page.locator('main [data-ratio]');
    await ratios.first().waitFor();
    expect(await page.locator('main [data-ratio]', { hasText: 'none set' }).count()).toBe(2);
    expect(await ratios.evaluateAll((all) => new Set(all.map((e) => Math.round(e.getBoundingClientRect().height))).size)).toBe(1);
  });
}

/** A name on two lines is pressed on each of them, and what stands under it keeps its own press. */
test('at 320, a name takes a finger on every line of it, and nothing of a button under it', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await page.goto('/?scene=console-extra-kubeadjust-many&welcome=off');
  const names = page.locator('main [data-phone-list] [data-name] a');
  await names.first().waitFor();
  let wrapped = 0;
  for (const name of await names.all()) {
    const lines = await name.evaluate((a) => {
      a.scrollIntoView({ block: 'center' });
      const text = document.createRange();
      text.selectNodeContents(a);
      const on = (x: number, y: number): boolean => a.contains(document.elementFromPoint(x, y));
      // How tall the area is over each end and the middle of each line.
      return [...text.getClientRects()].map((r) =>
        Math.min(
          ...[r.left + 2, (r.left + r.right) / 2, r.right - 2].map((x) => {
            const y = r.top + r.height / 2;
            let [up, down] = [0, 0];
            while (up < 60 && on(x, y - up)) up++;
            while (down < 60 && on(x, y + down)) down++;
            return up + down;
          }),
        ),
      );
    });
    // Points are settled on whole pixels: 43 of them make 44.
    expect(Math.min(...lines)).toBeGreaterThanOrEqual(43);
    const box = await name.evaluate((a) => [getComputedStyle(a, '::after').width, getComputedStyle(a, '::after').height].map(parseFloat));
    expect(Math.min(...box)).toBeGreaterThanOrEqual(44);
    if (lines.length > 1) wrapped++;
  }
  expect(wrapped).toBeGreaterThan(0);
  await names.first().evaluate((a) => {
    const under = document.createElement('button');
    under.textContent = 'Under';
    under.style.alignSelf = 'flex-start';
    a.closest('li')?.children[0]?.after(under);
    under.scrollIntoView({ block: 'center' });
  });
  expect((await touchFaults(names.first())).filter((f) => f.includes('over'))).toEqual([]);
});

/** From a wide window to a narrow one, a row that stays in sight does not move the page. */
test('a row still in sight is not moved when the table becomes the list', async ({ page }) => {
  await page.setViewportSize({ width: 700, height: 1400 });
  await page.goto('/?scene=console-extra-kubeadjust-many&welcome=off');
  await page.locator('main tr[data-namespace-card] a').first().focus();
  await page.waitForTimeout(300);
  const moved = (): Promise<number> => page.evaluate(() => [document.scrollingElement, ...document.querySelectorAll('main, main *')].reduce((sum, e) => sum + (e?.scrollTop ?? 0), 0));
  expect(await moved()).toBe(0);
  await page.setViewportSize({ width: 600, height: 1400 });
  const row = page.locator('main li[data-namespace-card]').first();
  await expect(row).toBeInViewport({ ratio: 1 });
  expect(await row.evaluate((e) => e.contains(document.activeElement))).toBe(true);
  expect(await moved()).toBe(0);
});
