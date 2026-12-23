import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Settings › Audit (#448)                                                    */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=settings-audit` and its three other answers, at 1280 and 390 in the
 * dark theme:
 *
 * - the acts are drawn, the page draws no sideways scroll, and the MCP filter
 *   keeps the calls of `kubetower mcp` only;
 * - an empty trail, an unreadable audit file and the server profile's standard
 *   output each draw one line, and only the unreadable one in the bad tone.
 */

test.use({ colorScheme: 'dark', timezoneId: 'UTC' });

const SHOTS = process.env['AUDIT_SHOTS'];

async function open(page: Page, scene: string, width: number, ready: string): Promise<void> {
  await page.setViewportSize({ width, height: 844 });
  await page.goto(`/?scene=${scene}`);
  await page.waitForSelector(ready);
}

async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    return doc.scrollWidth - doc.clientWidth;
  });
}

for (const width of [1280, 390]) {
  test(`the acts at ${String(width)}, then the MCP filter`, async ({ page }) => {
    await open(page, 'settings-audit', width, '[data-audit-act]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    const all = await page.locator('[data-audit-act]').count();
    expect(all).toBe(20);
    // Two statements, each with its database beside its object.
    await expect(page.locator('[data-audit-database]')).toHaveCount(2);
    if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit.png`, fullPage: true });

    await page.click('[data-audit-source="mcp"]');
    await expect(page.locator('[data-audit-act][data-source="console"]')).toHaveCount(0);
    const mcp = await page.locator('[data-audit-act][data-source="mcp"]').count();
    expect(mcp).toBe(9);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit-mcp.png`, fullPage: true });
  });

  test(`broken at ${String(width)}: the acts under a bad badge`, async ({ page }) => {
    await open(page, 'settings-audit-broken', width, '[data-audit="kept"] [data-audit-act]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await expect(page.locator('[data-audit-broken] [data-pill="bad"]')).toHaveCount(1);
    await expect(page.locator('[data-audit-act]')).toHaveCount(20);
    const badge = await page.locator('[data-audit-broken]').boundingBox();
    expect(badge !== null && badge.x + badge.width <= width).toBe(true);
    if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit-broken.png`, fullPage: true });
  });

  test(`broken and unreadable at ${String(width)}: the badge and the line`, async ({ page }) => {
    await open(page, 'settings-audit-broken-unreadable', width, '[data-audit="unreadable"] [data-audit-broken]');
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    await expect(page.locator('[data-audit="unreadable"] p')).toHaveCount(1);
    const badge = await page.locator('[data-audit-broken]').boundingBox();
    expect(badge !== null && badge.x + badge.width <= width).toBe(true);
    if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit-broken-unreadable.png`, fullPage: true });
  });

  for (const [scene, state] of [
    ['settings-audit-empty', 'empty'],
    ['settings-audit-unreadable', 'unreadable'],
    ['settings-audit-stdout', 'stdout'],
  ] as const) {
    test(`${state} at ${String(width)}: one line, drawn its own way`, async ({ page }) => {
      await open(page, scene, width, `[data-audit="${state}"]`);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      await expect(page.locator('[data-audit] p')).toHaveCount(1);
      const bad = await page.locator('[data-audit] p').evaluate((p) => p.classList.contains('text-bad'));
      expect(bad).toBe(state === 'unreadable');
      if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit-${state}.png`, fullPage: true });
    });
  }
}

/**
 * On a phone's one line, a debug session's cluster and pod are drawn whole: its
 * container does not take their place. Each is read by its own box, against
 * every box that could cut it, and not by the line's, which starts with the
 * person. The acts are the day's own.
 */
for (const width of [360, 390]) {
  test(`a debug session's cluster and pod are readable, at ${String(width)}`, async ({ page }) => {
    await page.clock.setFixedTime(new Date('2026-12-09T17:00:00Z'));
    await open(page, 'settings-audit', width, '[data-audit-act]');
    const line = page.locator('[title$=" p/a [istio-proxy]"]');
    await expect(line).toHaveCount(1);
    const drawn = await line.evaluate((el) => {
      const whole = (word: string): boolean => {
        const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
        for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
          const at = (node.textContent ?? '').indexOf(word);
          if (at < 0) continue;
          const range = document.createRange();
          range.setStart(node, at);
          range.setEnd(node, at + word.length);
          const box = range.getBoundingClientRect();
          if (box.width === 0) return false;
          for (let up = node.parentElement; up !== null; up = up.parentElement) {
            if (getComputedStyle(up).overflowX === 'visible') continue;
            const cut = up.getBoundingClientRect();
            if (box.left < cut.left - 0.5 || box.right > cut.right + 0.5) return false;
            // An ellipsis takes the place of the text before the edge.
            if (up.scrollWidth > up.clientWidth && getComputedStyle(up).textOverflow === 'ellipsis') return false;
          }
          return true;
        }
        return false;
      };
      return { cluster: whole('kind'), pod: whole('p/a'), text: el.textContent };
    });
    expect(drawn).toEqual({ cluster: true, pod: true, text: 'thomas · kind · p/a' });
    expect(await sideways(page)).toBeLessThanOrEqual(0);
  });
}

/**
 * An act of another day has its date over its time on a phone, so its outcome is
 * inside the list, as an act of the day's own is.
 */
for (const width of [360, 390]) {
  test(`every outcome of another day is inside the list, at ${String(width)}`, async ({ page }) => {
    await page.clock.setFixedTime(new Date('2026-12-11T17:00:00Z'));
    await open(page, 'settings-audit', width, '[data-audit-act]');
    await expect(page.locator('[data-audit-day]')).toHaveCount(20);
    const drawn = await page.locator('[data-audit-act]').evaluateAll((rows) =>
      rows.map((row) => {
        const list = (row.closest('table') as HTMLElement).parentElement as HTMLElement;
        const box = list.getBoundingClientRect();
        const outcome = (row.lastElementChild as HTMLElement).getBoundingClientRect();
        return { scroll: list.scrollWidth - list.clientWidth, inside: outcome.width > 0 && outcome.left >= box.left && outcome.right <= box.right + 0.5 };
      }),
    );
    expect(drawn).toHaveLength(20);
    expect(drawn.filter((row) => row.scroll > 0 || !row.inside)).toEqual([]);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${String(width)}-audit-other-day.png`, fullPage: true });
  });
}
