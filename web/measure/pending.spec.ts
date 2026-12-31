import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'nightly-export-of-every-invoice-to-the-accounting-archive-7f9c6d5b4-x2k8p';

/* Pod Debugging in the whole console: nothing to scroll sideways, and a phone cuts no word. */
for (const [scene, ready] of [
  ['extra-pending', 'main [data-row]'],
  ['extra-pending-pod', '[data-matrix]'],
] as const) {
  for (const width of [320, 390, 820, 1280]) {
    test(`at ${String(width)}, ${scene} scrolls no box sideways, long names included`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator(ready).first().waitFor();
      const read = () =>
        page.evaluate(() => {
          const all = [...document.querySelectorAll('main *')].filter((e) => e.closest('[data-filters]') === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth);
          return {
            past: all.filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 40)),
            cut: [...document.querySelectorAll('main [data-row] *, [data-fit-list] *')].filter((e) => all.includes(e) && getComputedStyle(e).overflowX !== 'visible').map((e) => e.textContent),
          };
        });
      const drawn = await read();
      expect(drawn.past).toEqual([]);
      if (width < 640) expect(drawn.cut).toEqual([]);
      await page.locator('main [data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).past).toEqual([]);
    });
  }
}

test('a pod is picked by keyboard, and its request laid over the nodes', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-pending&welcome=off');
  const pick = page.locator('main [data-row] button').first();
  await pick.focus();
  await page.keyboard.press('Enter');
  await expect(pick).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('[data-fill="pod"]').first()).toBeVisible();
  await page.keyboard.press('Space');
  await expect(page.locator('[data-fill="pod"]')).toHaveCount(0);
});

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['extra-pending', 'extra-pending-pod', 'extra-pending-nominated', 'extra-pending-scaler-coming', 'extra-pending-scaler-chosen', 'extra-pending-scaler-many']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      // The one it is about, whole.
      expect(await page.locator('main h1').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0).map((e) => e.textContent))).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}

/** A managed cluster's nodes have long names: they give way before the pod's name, its namespace and its reason. */
for (const width of [640, 820, 1280]) {
  test(`at ${String(width)} in the console, a long node name leaves the pod's whole`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-pending-long&welcome=off');
    await page.locator('main [data-closest]').first().waitFor();
    const rows = await page.locator('main [data-row]').evaluateAll((all) =>
      all.map((row) => {
        const wide = (at: string) => row.querySelector(at)?.getBoundingClientRect().width ?? 0;
        const cut = [...row.querySelectorAll('[data-name], [data-namespace]')].filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0).map((e) => e.textContent);
        return { cut, squeezed: wide('[data-closest]') > 0 && wide('[data-why]') <= wide('[data-closest]') };
      }),
    );
    expect(rows.length).toBeGreaterThan(5);
    expect(rows.flatMap((r) => r.cut)).toEqual([]);
    expect(rows.filter((r) => r.squeezed)).toEqual([]);
    // The end that tells a node from its neighbours is drawn.
    expect(await page.locator('main [data-closest]').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent))).toEqual([]);
    expect(await sideways(page)).toBe(0);
  });
}

/** A pod with a GPU and a volume has more checks: its table never scrolls sideways, and says them in words where they do not fit. */
for (const width of [320, 640, 820, 1280, 1600, 1920]) {
  test(`at ${String(width)} in the console, a pod of twelve checks scrolls nothing sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-pending-checks&welcome=off');
    await page.locator('[data-matrix]').waitFor();
    const past = () => page.locator('[data-matrix] *').evaluateAll((all) => all.filter((e) => /auto|scroll/.test(getComputedStyle(e).overflowX) && e.clientWidth > 0 && e.scrollWidth > e.clientWidth).length);
    await expect.poll(past).toBe(0);
    await expect(page.locator('[data-matrix] :is([role="table"], [data-fit-list]):visible')).toHaveCount(1);
    expect(await sideways(page)).toBe(0);
  });
}

/** The table has a whole line at 820, and half of one at 1280, beside the room on the nodes. */
test('a pod of twelve checks has its table back with the room for it', async ({ page }) => {
  await page.setViewportSize({ width: 820, height: 900 });
  await page.goto('/?scene=console-extra-pending-checks&welcome=off');
  const table = page.locator('[data-matrix="table"] [role="table"]');
  await expect(table).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(page.locator('[data-matrix="words"] [data-fit-list]')).toBeVisible();
  await expect(table).toHaveCount(0);
  await page.setViewportSize({ width: 820, height: 900 });
  await expect(table).toBeVisible();
});
