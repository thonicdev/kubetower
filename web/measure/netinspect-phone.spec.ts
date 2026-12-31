import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';

test.use({ hasTouch: true });

/* The four lists under the graph, each behind its tab. */
for (const scene of ['extra-netinspect', 'extra-netinspect-many']) {
  for (const [tab, rows] of [
    ['pods', '[data-pod]'],
    ['policies', '[data-policy]'],
    ['namespaces', '[data-namespace]'],
    ['flows', '[data-flow-row]'],
  ] as const) {
    phoneList({
      scene,
      rows,
      press: `[data-list-tab="${tab}"]`,
      grid: '[data-matrix]',
      ...(tab === 'pods' ? { small: 'button' } : {}),
      // The table says "1 pods", the list "1 pod"; and a namespace's pods are in each of its fractions.
      ...(tab === 'policies' ? { without: /^pods$/ } : {}),
      repeats: tab === 'namespaces',
      inert: tab === 'policies' || tab === 'flows',
    });
  }
}

for (const width of [320, 390]) {
  test(`at ${String(width)}, a namespace's two bars are on the middle of their word, and one under the other where they wrap`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-netinspect&welcome=off');
    await page.locator('[data-list-tab="namespaces"]').first().click();
    const row = page.locator('main [data-phone-list] [data-namespace]').first();
    await row.waitFor();
    const [into, out] = await row.locator('[data-isolated]').evaluateAll((all) =>
      all.map((e) => {
        const middle = (at: Element | null | undefined): number => {
          const box = at?.getBoundingClientRect();
          return box === undefined ? NaN : box.top + box.height / 2;
        };
        return { off: Math.abs(middle(e.firstElementChild) - middle(e.querySelector('svg'))), top: e.getBoundingClientRect().top, bar: (e.querySelector('svg')?.getBoundingClientRect().left ?? NaN) - e.getBoundingClientRect().left, left: e.getBoundingClientRect().left };
      }),
    );
    expect(into?.off).toBeLessThanOrEqual(1);
    expect(out?.off).toBeLessThanOrEqual(1);
    expect(out?.bar).toBeCloseTo(into?.bar ?? NaN, 1);
    expect((out?.top ?? 0) > (into?.top ?? 0)).toBe(width === 320);
    if (width === 320) expect(out?.left).toBe(into?.left);
  });
}
