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

/** One application: its resources and the address of its server are read whole, and the page scrolls one way,
 *  on both sides of the width where the list becomes a table and of the one where the events go beside it. */
for (const width of [320, 390, 640, 664, 680, 696, 712, 728, 760, 820, 1279, 1280, 1288]) {
  for (const scene of ['extra-argocd-app', 'extra-argocd-app-long']) {
    test(`at ${String(width)} in the console, ${scene} says its resources and its server whole`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      const list = page.locator('#argocd-panel-resources [data-resource-list]:visible');
      const table = page.locator('#argocd-panel-resources table:visible');
      const rows = page.locator('#argocd-panel-resources :is([data-resource-list] li, tbody tr):visible');
      await expect(rows).toHaveCount(scene === 'extra-argocd-app' ? 2 : 4);
      // One of the two forms, and as a table from a desktop's width.
      expect((await list.count()) + (await table.count())).toBe(1);
      if (width <= 640) await expect(list).toHaveCount(1);
      if (width >= 820) await expect(table).toHaveCount(1);
      const listed = (await list.count()) === 1;
      for (const row of await rows.allInnerTexts()) {
        expect(row).toMatch(/Synced|Out ?Of ?Sync/i);
        expect(row).toMatch(/Healthy|Progressing|not reported/i);
        if (listed) expect(row).toMatch(/Sync\s[^]*Health\s/);
      }
      // Every resource the console can open has its manifest one press away.
      await expect(rows.getByRole('link', { name: 'Manifest' })).toHaveCount(2);
      // A name is read in words, not letter by letter.
      if (!listed) {
        const name = await table.locator('tbody tr:first-child td:nth-child(2)').boundingBox();
        expect(name?.width).toBeGreaterThanOrEqual(140);
      }
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.evaluate(() => {
        const beyond = (box: Element) => {
          const edge = box.getBoundingClientRect().right;
          return [...box.querySelectorAll('*')].filter((e) => e.getBoundingClientRect().right > edge).map((e) => e.textContent);
        };
        const out = [...document.querySelectorAll('[data-app-head], [data-outofsync] li, [data-resource-list] li')].flatMap(beyond);
        const boxes = [...document.querySelectorAll('main *')].filter((e) => e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll|hidden/.test(getComputedStyle(e).overflowX) && !e.matches('.sr-only')).map((e) => (e.textContent ?? '').slice(0, 60));
        return { out, boxes };
      });
      expect(past).toEqual({ out: [], boxes: [] });
    });
  }
}

/** Under a finger, the name and the manifest of a row each take 44px, and neither takes the other's press. */
for (const width of [320, 390]) {
  for (const scene of ['extra-argocd-app', 'extra-argocd-app-long']) {
    test(`under a finger at ${String(width)}, ${scene} gives each link of a row 44px`, async ({ browser, baseURL }) => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, hasTouch: true, ...(baseURL === undefined ? {} : { baseURL }) });
      const page = await context.newPage();
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      const links = page.locator('[data-resource-list] a');
      await expect(links).toHaveCount(4);
      for (const link of await links.all()) {
        await link.evaluate((e) => e.scrollIntoView({ block: 'center' }));
        const taken = await link.evaluate((e) => {
          const box = e.getBoundingClientRect();
          const x = box.left + box.width / 2;
          let rows = 0;
          for (let y = Math.floor(box.top) - 60; y < box.bottom + 60; y++) if (document.elementFromPoint(x, y + 0.5) === e) rows++;
          return rows;
        });
        expect(taken).toBeGreaterThanOrEqual(44);
      }
      await context.close();
    });
  }
}
