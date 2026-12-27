import { expect, test } from '@playwright/test';

/* Labels and dates of two extras in the whole console, whose rail and menu
 * take room a window's width does not tell. */
for (const width of [320, 390, 768, 1024, 1280]) {
  test(`at ${String(width)}, no two labels of Cert Manager's strip overlap`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-certmanager');
    await expect(page.locator('[data-marks]')).toBeVisible();
    const boxes = await page.locator('[data-marks] > span').evaluateAll((all) =>
      all.map((e) => ({ label: e.textContent, box: e.getBoundingClientRect() })).filter((m) => m.box.width > 0).map((m) => ({ label: m.label, left: m.box.left, right: m.box.right })),
    );
    expect(boxes.map((b) => b.label)).toEqual(expect.arrayContaining(['Today', '+30 d', '+60 d', '+90 d']));
    const card = await page.getByRole('region', { name: 'At a glance' }).boundingBox();
    expect(Math.max(...boxes.map((b) => b.right))).toBeLessThanOrEqual((card?.x ?? 0) + (card?.width ?? 0));
    // Four pixels apart at least: touching labels read as one.
    expect(boxes.filter((b, i) => i > 0 && b.left < (boxes[i - 1]?.right ?? 0) + 4)).toEqual([]);
  });
}

for (const [width, spacing] of [[320, '0'], [320, '0.08em'], [390, '0'], [390, '0.08em'], [1280, '0']] as const) {
  test(`at ${String(width)}, every expiry is whole on the screen${spacing === '0' ? '' : ', glyphs widened'}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-certmanager');
    await expect(page.locator('[data-cert]').first()).toBeVisible();
    // The longest words an expiry has, a certificate forgotten for years.
    await page.locator('[data-days] > span').first().evaluate((e, wider) => {
      e.textContent = 'expired 1234 days ago';
      // A machine without this one's font may draw a wider one.
      (e.closest('table') as HTMLElement).style.letterSpacing = wider;
    }, spacing);
    const cut = await page.locator('[data-days] > span').evaluateAll((all) =>
      all
        .filter((e) => {
          const edge = (e.closest('table')?.parentElement as Element).getBoundingClientRect().right;
          return e.scrollWidth > e.clientWidth || e.getBoundingClientRect().right > edge || e.getClientRects().length !== 1;
        })
        .map((e) => e.textContent),
    );
    expect(cut).toEqual([]);
  });
}

for (const width of [768, 800, 1000, 1024, 1280]) {
  test(`at ${String(width)}, when a job last failed is one line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubecron');
    const last = page.locator('table span', { hasText: /^last .+ ago$/ });
    await expect(last.first()).toBeVisible();
    const drawn = await last.evaluateAll((all) =>
      all.map((e) => {
        const cell = (e.closest('td') as Element).getBoundingClientRect();
        const box = e.getBoundingClientRect();
        return { tall: box.height > 1.5 * parseFloat(getComputedStyle(e).lineHeight), past: box.right > cell.right + 0.5 };
      }),
    );
    expect(drawn.filter((d) => d.tall || d.past)).toEqual([]);
  });
}
