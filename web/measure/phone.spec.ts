import { expect, test, type Page } from '@playwright/test';
import { show } from './layoutkit';

/* -------------------------------------------------------------------------- */
/* A phone: a list reads, and every control takes a finger                     */
/* -------------------------------------------------------------------------- */

// Touch without `isMobile`: the harness's document has no viewport meta, so a
// mobile page would be laid out 980px wide and measure a desktop.
test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

/** Every control drawn in the window, with its box, that is under 44px in
 *  either direction: what a finger misses. */
async function small(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = [];
    const selector = 'button, a[href], input:not([type="hidden"]), select, [role="button"], [role="switch"], [role="tab"], summary';
    for (const node of document.querySelectorAll<HTMLElement>(selector)) {
      const box = node.getBoundingClientRect();
      if (box.width === 0 || box.height === 0) continue;
      if (box.right <= 0 || box.bottom <= 0 || box.left >= window.innerWidth || box.top >= window.innerHeight) continue;
      if (node.closest("[inert]") !== null) continue;
      const style = getComputedStyle(node);
      // Transparent is not out of reach: a control drawn on hover still takes
      // a tap where it sits. Only one that takes no press is left out.
      if (style.visibility === 'hidden' || style.pointerEvents === 'none') continue;
      // A control inside a label or a row takes the target of what holds it.
      const target = node.closest('label') ?? node;
      const area = target.getBoundingClientRect();
      if (area.width >= 44 && area.height >= 44) continue;
      const name = node.getAttribute('aria-label') ?? node.textContent.trim().slice(0, 24);
      const where = node.closest('#panel table') === null ? '' : 'list ';
      out.push(`${where}${node.tagName.toLowerCase()} "${name}" ${String(Math.round(area.width))}x${String(Math.round(area.height))}`);
    }
    return out;
  });
}

test('at 390 every pod name of the list is whole', async ({ page }) => {
  await show(page, 'console-pods');
  await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
  await expect(page.locator('#panel table[data-phone]')).toHaveCount(1);
  const cut = await page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid] td')]
      .map((cell) => cell.querySelector<HTMLElement>('span.break-all, span.truncate'))
      .filter((name): name is HTMLElement => name !== null && name.scrollWidth > name.clientWidth + 1)
      .map((name) => name.textContent),
  );
  expect(cut, 'a name is ellipsized').toEqual([]);
});

test('at 390 no control of the Pods page is under 44px', async ({ page }) => {
  await show(page, 'console-pods');
  await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
  const found = await small(page);
  console.log(`390, Pods: ${String(found.length)} under 44px\n  ${found.join('\n  ')}`);
  expect(found).toEqual([]);
});

test('at 390 a tapped row draws no control under 44px, its menu included', async ({ page }) => {
  await show(page, 'console-pods');
  const row = page.locator('#panel tbody tr[data-rowid]').nth(1);
  await row.waitFor();
  await row.locator('td').first().tap({ position: { x: 200, y: 60 } });
  const menu = row.locator('[data-row-menu]');
  await expect(menu).toHaveCount(1);
  const box = await menu.boundingBox();
  console.log(`390, a tapped row's menu: ${String(box?.width)}x${String(box?.height)}`);
  expect(box?.width ?? 0).toBeGreaterThanOrEqual(44);
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  const found = (await small(page)).filter((each) => each.startsWith('list '));
  console.log(`390, Pods after a tap: ${String(found.length)} under 44px\n  ${found.join('\n  ')}`);
  expect(found).toEqual([]);
});

test('at 390 a row is as tall as the row window counts, and its targets stay in it', async ({ page }) => {
  await show(page, 'console-pods');
  await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
  const rows = await page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid]')].map((row) => {
      const box = row.getBoundingClientRect();
      const name = row.querySelector<HTMLElement>('span.break-all');
      const lines = name === null ? 0 : Math.round(name.getBoundingClientRect().height / parseFloat(getComputedStyle(name).lineHeight));
      const out = [...row.querySelectorAll<HTMLElement>('label, [data-row-menu]')]
        .map((target) => target.getBoundingClientRect())
        .filter((area) => area.top < box.top - 0.5 || area.bottom > box.bottom + 0.5).length;
      return { height: box.height, lines, out };
    }),
  );
  const oneLine = rows.filter((row) => row.lines === 1);
  console.log(`390, rows: ${rows.map((row) => `${String(row.height)}/${String(row.lines)}`).join(' ')}`);
  expect(oneLine.length).toBeGreaterThan(3);
  for (const row of oneLine) expect(row.height).toBe(81);
  expect(rows.filter((row) => row.out > 0), 'a target reaches into the next row').toEqual([]);
});

test.describe('a table under a finger', () => {
  test.use({ viewport: { width: 1280, height: 844 } });
  test('at 1280 a row is 44px and its targets stay in it', async ({ page }) => {
    await show(page, 'console-pods');
    await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
    await expect(page.locator('#panel table[data-phone]')).toHaveCount(0);
    const rows = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid]')].map((row) => {
        const box = row.getBoundingClientRect();
        const out = [...row.querySelectorAll<HTMLElement>('label, [data-row-menu]')]
          .map((target) => target.getBoundingClientRect())
          .filter((area) => area.top < box.top - 0.5 || area.bottom > box.bottom + 0.5).length;
        const tick = row.querySelector<HTMLElement>('label')?.getBoundingClientRect();
        const name = row.querySelector<HTMLElement>('label + span')?.getBoundingClientRect();
        const covers = tick !== undefined && name !== undefined && tick.right > name.left + 0.5;
        return { height: box.height, out, covers };
      }),
    );
    console.log(`1280 touch, rows: ${[...new Set(rows.map((row) => row.height))].join(' ')}`);
    expect([...new Set(rows.map((row) => row.height))]).toEqual([44]);
    expect(rows.filter((row) => row.out > 0), 'a target reaches into the next row').toEqual([]);
    expect(rows.filter((row) => row.covers), "a tick's area covers its name").toEqual([]);
  });
});

/** A stand-in log stream: long lines, a JSON one among them. */
async function longLines(page: Page): Promise<void> {
  await page.addInitScript(() => {
    type Source = { onmessage: ((event: { data: string }) => void) | null };
    const sources: Source[] = [];
    class StandIn {
      static readonly CONNECTING = 0;
      static readonly OPEN = 1;
      static readonly CLOSED = 2;
      readyState = 1;
      onmessage: ((event: { data: string }) => void) | null = null;
      onerror: (() => void) | null = null;
      constructor() {
        sources.push(this);
      }
      close(): void {
        this.readyState = 2;
      }
      addEventListener(): void {}
      removeEventListener(): void {}
    }
    const scope = window as unknown as Record<string, unknown>;
    scope.EventSource = StandIn;
    scope.__lines = (): void => {
      const source = sources[sources.length - 1];
      for (let n = 0; n < 12; n++) {
        const text = JSON.stringify({ level: 'info', ts: '2026-12-20T10:12:04.512Z', caller: 'tsdb/head.go:842', msg: 'Head GC completed', series: 48211 + n });
        source?.onmessage?.({ data: JSON.stringify({ type: 'line', text }) });
      }
    };
  });
}

test('at 390 a long JSON log line wraps, the dock goes full height, and its controls take a finger', async ({ page }) => {
  await longLines(page);
  await show(page, 'dock-log');
  await page.getByRole('button', { name: 'More log options' }).waitFor();
  await page.evaluate('window.__lines()');
  const line = page.locator('#dock').getByText('Head GC completed').first();
  await line.waitFor();
  const sideways = await page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('#dock *')]
      .filter((node) => !node.classList.contains('sr-only') && getComputedStyle(node).overflowX !== 'visible' && node.scrollWidth > node.clientWidth + 1)
      .map((node) => `${node.tagName.toLowerCase()}[${node.getAttribute('role') ?? node.className.slice(0, 60)}] ${String(node.scrollWidth)}>${String(node.clientWidth)}`),
  );
  console.log(`390, dock: sideways ${sideways.join('; ')}`);
  expect(sideways.filter((each) => !each.includes('[tablist]')), 'a log box scrolls sideways').toEqual([]);
  const lineBox = await line.boundingBox();
  expect(lineBox?.height ?? 0, 'the JSON line is not wrapped').toBeGreaterThan(30);

  const before = (await page.locator('#dock').boundingBox())?.height ?? 0;
  await page.getByRole('button', { name: 'Panel at full height' }).click();
  const after = (await page.locator('#dock').boundingBox())?.height ?? 0;
  console.log(`390, dock: ${String(Math.round(before))}px, then ${String(Math.round(after))}px of 844`);
  expect(after, 'the dock did not grow').toBeGreaterThan(before + 200);
  await page.getByRole('button', { name: 'Panel back to its height' }).click();
  expect((await page.locator('#dock').boundingBox())?.height ?? 0).toBeCloseTo(before, 0);

  const found = (await small(page)).filter((each) => !each.includes('Select '));
  console.log(`390, dock: ${String(found.length)} under 44px\n  ${found.join('\n  ')}`);
  expect(found).toEqual([]);
});
