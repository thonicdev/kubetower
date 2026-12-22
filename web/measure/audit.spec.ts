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
    expect(all).toBe(19);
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
    await expect(page.locator('[data-audit-act]')).toHaveCount(19);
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
 * A debug session's container beside its pod, on a phone's one line: drawn
 * whole in its brackets, the pod's name cut before it; one longer than the line
 * is cut itself, and still leaves some of the name. The acts are the day's own:
 * a date before the time makes the list wider than a phone, and it scrolls in
 * its own box.
 */
for (const width of [360, 390]) {
  test(`a debug session keeps its container beside a pod's cut name, at ${String(width)}`, async ({ page }) => {
    await page.clock.setFixedTime(new Date('2026-12-09T17:00:00Z'));
    await open(page, 'settings-audit', width, '[data-audit-container-short]');
    const read = (as?: string) =>
      page.locator('[data-audit-container-short]').evaluate((container, written) => {
        if (written !== undefined) container.textContent = `[${written}]`;
        const name = container.previousElementSibling as HTMLElement;
        const line = container.parentElement as HTMLElement;
        const list = container.closest('table')?.parentElement as HTMLElement;
        const box = container.getBoundingClientRect();
        return {
          text: container.textContent,
          whole: container.scrollWidth <= container.clientWidth,
          inside: box.width > 0 && box.right <= Math.min(line.getBoundingClientRect().right, list.getBoundingClientRect().right) + 0.5,
          after: box.left >= name.getBoundingClientRect().right - 0.5,
          nameDrawn: name.clientWidth,
          nameCut: name.scrollWidth > name.clientWidth,
          tall: line.getBoundingClientRect().height <= parseFloat(getComputedStyle(line).lineHeight) + 1,
        };
      }, as);
    for (const [as, whole] of [[undefined, true], ['istio-proxy', true], ['a-container-with-a-name-longer-than-the-line', false]] as const) {
      const cell = await read(as);
      expect(cell.nameCut, `${cell.text ?? ''}: the name is not cut, so what gives way is not tested`).toBe(true);
      expect(cell.whole, `${cell.text ?? ''}: drawn whole`).toBe(whole);
      expect([cell.inside, cell.after, cell.tall], `${cell.text ?? ''}: in the line, after the name, on one line`).toEqual([true, true, true]);
      expect(cell.nameDrawn, `${cell.text ?? ''}: nothing is left of the name`).toBeGreaterThan(16);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
    }
  });
}
