import { expect, test, type Locator, type Page } from '@playwright/test';
import { LARGER, twiceAsLarge } from './larger';
import { phoneList } from './phone-list';
import { touchFaults } from './touch';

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
      ...(tab === 'pods' ? { small: 'button' } : tab === 'namespaces' ? { small: '[data-name] button' } : {}),
      // The table says "1 pods", the list "1 pod"; a namespace's pods are in each of its fractions, and no default deny is said by nothing.
      ...(tab === 'policies' ? { without: /^pods$/ } : tab === 'namespaces' ? { without: /^—$/ } : {}),
      adds: { pods: /^policy$/, policies: /^pod$/, namespaces: /^policy$/, flows: /^(→|flow)$/ }[tab],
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

/** Opens one of the four lists on a phone. */
async function openList(page: Page, tab: string, rows: string, width = 390): Promise<Locator> {
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/?scene=console-extra-netinspect&welcome=off');
  await page.locator(`[data-list-tab="${tab}"]`).first().click();
  const all = page.locator(`main [data-phone-list] ${rows}`);
  await all.first().waitFor();
  return all;
}

for (const [side, other] of [['from', 'to'], ['to', 'from']] as const) {
  test(`${side} of a pod in the list asks the verdict ${side} that pod`, async ({ page }) => {
    const row = (await openList(page, 'pods', '[data-pod]')).nth(1);
    const pod = (await row.getAttribute('data-pod')) ?? '';
    const [asked, kept] = [page.locator(`main input[name="${side}"]`), page.locator(`main input[name="${other}"]`)];
    const before = await kept.inputValue();
    expect([await asked.inputValue(), before]).not.toContain(pod);
    await row.getByRole('button', { name: side, exact: true }).tap();
    await expect(asked).toHaveValue(pod);
    await expect(kept).toHaveValue(before);
  });
}

test('the search of the pods and the first name each have their own room', async ({ page }) => {
  const row = (await openList(page, 'pods', '[data-pod]')).first();
  const name = row.locator('[data-name] a');
  await name.evaluate((e) => e.scrollIntoView({ block: 'center' }));
  expect(await touchFaults(name)).toEqual([]);
});

test('the policies have their kind in their key, and a place to end a line after each comma', async ({ page }) => {
  const all = await openList(page, 'policies', '[data-policy]');
  for (const key of await all.evaluateAll((rows) => rows.map((e) => e.getAttribute('data-row-key') ?? ''))) expect(key.split('/')).toHaveLength(3);
  expect((await all.allTextContents()).filter((text) => /,\S/.test(text))).toEqual([]);
});

for (const larger of LARGER)
test(`a namespace's two bars with their largest figures stay inside the list with ${larger} twice as large`, async ({ page }) => {
  const all = await openList(page, 'namespaces', '[data-namespace]');
  await twiceAsLarge(page, larger);
  const past = await all.evaluateAll((rows) => {
    return rows.flatMap((row) => {
      const figures = [...row.querySelectorAll('[data-isolated] .tabular-nums')];
      for (const e of figures) e.textContent = '12345 / 12345';
      return figures.filter((e) => e.getBoundingClientRect().right > row.getBoundingClientRect().right).map((e) => e.textContent);
    });
  });
  expect(past).toEqual([]);
});
