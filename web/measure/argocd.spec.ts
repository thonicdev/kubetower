import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'prometheus-example-monitoring-stack-with-a-name-that-goes-on-in-every-region';

/* The Delivery Center in the whole console: it scrolls one way, and a phone cuts no name. */
for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)}, the Delivery Center scrolls no box sideways, long names included`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd&welcome=off');
    await expect(page.locator('[data-project]').first()).toBeVisible();
    const read = () =>
      page.evaluate(() => {
        const inside = [...document.querySelectorAll('[data-app] *, [data-project] *, main')];
        return {
          past: inside.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0 && /auto|scroll/.test(getComputedStyle(e).overflowX)).length,
          cut: inside.filter((e) => e.clientWidth > 0 && getComputedStyle(e).overflowX === 'hidden' && e.scrollWidth > e.clientWidth).map((e) => e.textContent),
        };
      });
    expect(await read()).toEqual({ past: 0, cut: [] });
    await page.locator('[data-app] a > span:first-child > span > span, [data-project] > button').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
    const long = await read();
    expect(long.past).toBe(0);
    if (width < 640) expect(long.cut).toEqual([]);
  });
}

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box.
 *  Nor on a tablet or a small window, where a table that keeps its columns squeezes them. The longest word of the
 *  Flux table is a reason of 23 letters. */
for (const width of [320, 350, 360, 375, 390, 640, 820, 1024, 1280]) {
  for (const [scene, letters] of [['extra-argocd', 12], ['extra-argocd-flux', 24]] as const) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page, letters)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}

for (const [width, lines] of [[320, 3], [390, 2]] as const) {
  test(`at ${String(width)} in the console, the counts have the width, and the button leaves the name alone`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd&welcome=off');
    await page.locator('main [data-filters]').waitFor();
    const drawn = await page.evaluate(() => {
      const name = document.querySelector('main h1') as Element;
      const letters = document.createRange();
      letters.selectNodeContents(name);
      const button = [...document.querySelectorAll('main button')].find((b) => /Refresh|Reading/.test(b.textContent)) as Element;
      return {
        lines: new Set([...document.querySelectorAll('main [data-filters] li')].map((e) => Math.round(e.getBoundingClientRect().top))).size,
        apart: button.getBoundingClientRect().left - letters.getBoundingClientRect().right,
        below: (document.querySelector('main [data-filters]') as Element).getBoundingClientRect().top - button.getBoundingClientRect().bottom,
      };
    });
    expect(drawn.lines).toBeLessThanOrEqual(lines);
    expect(drawn.apart).toBeGreaterThan(0);
    expect(drawn.below).toBeGreaterThanOrEqual(-4);
  });
}

/** Argo CD's own page is one press from a tile, and the tile's page another: neither opens the other. */
for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)} in the console, a tile and its link to Argo CD are two`, async ({ page, context }) => {
    await context.route('https://argocd.example.com/**', (route) => route.fulfill({ contentType: 'text/html', body: 'Argo CD' }));
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd&welcome=off');
    const arrow = page.locator('[data-app] [data-external]').first();
    await arrow.waitFor();
    await page.locator('[data-app] a > span:first-child > span > span:first-child').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
    const drawn = await page.locator('[data-app]').evaluateAll((all) => {
      const heights = () => all.map((e) => e.getBoundingClientRect().height);
      const over = all.filter((e) => {
        const box = (e.querySelector('[data-external]') as Element).getBoundingClientRect();
        const walk = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
        for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
          const range = document.createRange();
          range.selectNodeContents(node);
          // The letters an ellipsis takes away are not drawn.
          const edge = (node.parentElement as Element).getBoundingClientRect().right;
          if ([...range.getClientRects()].some((r) => Math.min(r.right, edge) > box.left && r.left < box.right && r.bottom > box.top && r.top < box.bottom)) return true;
        }
        return false;
      }).length;
      const small = all.filter((e) => (e.querySelector('[data-external]') as Element).getBoundingClientRect().width < 24).length;
      const before = heights();
      for (const e of all) e.querySelector('[data-external]')?.parentElement?.remove();
      return { tiles: all.length, over, small, taller: heights().filter((h, i) => h !== before[i]).length };
    });
    expect(drawn).toEqual({ tiles: 10, over: 0, small: 0, taller: 0 });

    await page.reload();
    await arrow.waitFor();
    const here = page.url();
    const [clicked] = await Promise.all([context.waitForEvent('page'), arrow.click()]);
    expect(clicked.url()).toMatch(/^https:\/\/argocd\.example\.com\/applications\//);
    await clicked.close();
    // The keyboard: the tile, then its link.
    const tile = page.locator('[data-app] a').first();
    await tile.focus();
    await page.keyboard.press('Tab');
    await expect(arrow).toBeFocused();
    const [pressed] = await Promise.all([context.waitForEvent('page'), page.keyboard.press('Enter')]);
    expect(pressed.url()).toMatch(/^https:\/\/argocd\.example\.com\/applications\//);
    await pressed.close();
    expect(page.url()).toBe(here);
    await expect(arrow).toBeVisible();

    await tile.focus();
    await page.keyboard.press('Enter');
    await expect(page.locator('[data-app]')).toHaveCount(0);
    expect(context.pages()).toHaveLength(1);
  });
}

/** One application: its resources and the address of its server are read whole, and the page scrolls one way. */
for (const width of [320, 390, 640, 820, 1280]) {
  for (const scene of ['extra-argocd-app', 'extra-argocd-app-long']) {
    test(`at ${String(width)} in the console, ${scene} says its resources and its server whole`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      const names = page.locator('#argocd-panel-resources :is([data-resource-list] li, tbody tr):visible');
      await expect(names).toHaveCount(scene === 'extra-argocd-app' ? 2 : 3);
      // One of the two forms, and as a table from a desktop's width.
      await expect(page.locator('#argocd-panel-resources table:visible')).toHaveCount(width >= 820 ? 1 : 0);
      for (const row of await names.allInnerTexts()) expect(row).toMatch(/Synced|Out ?Of ?Sync/i);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.evaluate(() => {
        const head = document.querySelector('[data-app-head]') as Element;
        const edge = head.getBoundingClientRect().right;
        const out = [...head.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > edge).map((e) => e.textContent);
        const boxes = [...document.querySelectorAll('main *')].filter((e) => e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll|hidden/.test(getComputedStyle(e).overflowX) && !e.matches('.sr-only')).map((e) => (e.textContent ?? '').slice(0, 60));
        return { out, boxes };
      });
      expect(past).toEqual({ out: [], boxes: [] });
    });
  }
}
