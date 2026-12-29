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
      // What takes a press past the drawing: an empty `::after` around it.
      const past = getComputedStyle(node, '::after');
      const more = (side: 'top' | 'bottom' | 'left' | 'right'): number => (past.content === '""' && past.position === 'absolute' ? Math.max(0, -parseFloat(past[side])) : 0);
      if (area.width + more('left') + more('right') >= 44 && area.height + more('top') + more('bottom') >= 44) continue;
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
  // The whole page after the tap, the drawer the tap opened included.
  await expect(page.locator('[role="tablist"][aria-label="Panels"]')).toBeVisible();
  const found = await small(page);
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
  for (const row of oneLine) expect(row.height).toBe(87);
  expect(rows.filter((row) => row.out > 0), 'a target reaches into the next row').toEqual([]);
});

for (const [width, scene] of [
  [360, 'console-pods'],
  [390, 'console-pods'],
  [390, 'console-pods-statuses'],
  [430, 'console-pods'],
] as const) {
  test(`at ${String(width)} ${scene} draws a value under a name whole or not at all`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await show(page, scene);
    await page.locator('[data-phone-rest]').first().waitFor();
    const fields = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('[data-phone-rest]')].flatMap((rest) => {
        const end = rest.getBoundingClientRect().bottom;
        return [...rest.querySelectorAll<HTMLElement>('[data-phone-field]')].map((field) => {
          // The tallest thing in it: a status pill is taller than its line of text.
          const drawn = [field, ...field.querySelectorAll('*')].map((node) => node.getBoundingClientRect());
          const top = Math.min(...drawn.map((box) => box.top));
          const bottom = Math.max(...drawn.map((box) => box.bottom));
          return { key: field.dataset.phoneField, seen: top < end, cut: top < end && bottom > end + 0.5 };
        });
      }),
    );
    expect(fields.filter((field) => field.cut).map((field) => field.key), 'a value is cut across').toEqual([]);
    expect(fields.filter((field) => field.seen && field.key?.startsWith('restarts')).length, 'no restarts drawn').toBeGreaterThan(3);
  });
}

for (const width of [320, 390]) {
  for (const [kind, label] of [
    ['resourcequotas', 'Used of hard'],
    ['secrets', 'Key names'],
    ['clusterrolebindings', 'Bound to'],
  ] as const) {
    test(`at ${String(width)} "${label}" stays on the line of its long value`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await show(page, `console-${kind}`);
      await page.locator('[data-phone-rest]').first().waitFor();
      const fields = await page.evaluate((wanted) =>
        [...document.querySelectorAll<HTMLElement>('[data-phone-field]')].map((field) => {
          const [name, value] = [...field.children] as HTMLElement[];
          const box = field.getBoundingClientRect();
          const drawn = [name, value].map((node) => node?.getBoundingClientRect());
          return {
            label: name?.textContent,
            wanted: name?.textContent === wanted,
            out: drawn.some((one) => one !== undefined && (one.top < box.top - 0.5 || one.bottom > box.bottom + 0.5 || one.right > box.right + 0.5)),
            cut: (value?.scrollWidth ?? 0) > (value?.clientWidth ?? 0),
            room: value?.clientWidth ?? 0,
          };
        }), label);
      expect(fields.filter((field) => field.out).map((field) => field.label), 'drawn over the line beside it').toEqual([]);
      const long = fields.filter((field) => field.wanted);
      expect(long.some((field) => field.cut), 'no value is too long for its line').toBe(true);
      for (const field of long) expect(field.room, 'nothing left of the value').toBeGreaterThan(60);
    });
  }
}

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

  test('at 1280 a row with a copy button is 44px, the button is whole in its cell, and takes a tap across the row and 10px right', async ({
    page,
  }) => {
    await show(page, 'console-pods-ip');
    await page.locator('#panel tbody tr[data-rowid] button[data-copy-state]').first().waitFor();
    const rows = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid]')].map((row) => {
        const box = row.getBoundingClientRect();
        let scroller = row.parentElement;
        while (scroller !== null && !['auto', 'scroll'].includes(getComputedStyle(scroller).overflowY)) scroller = scroller.parentElement;
        const view = scroller?.getBoundingClientRect();
        // A row the list shows whole: one under the header or past the end of
        // the view takes no tap there.
        const whole = view !== undefined && box.top >= view.top + 40 && box.bottom <= Math.min(view.bottom, window.innerHeight);
        const copy = whole ? row.querySelector<HTMLElement>('button[data-copy-state]') : null;
        const cell = copy?.closest('td')?.getBoundingClientRect();
        const area = copy?.getBoundingClientRect();
        if (copy === null || cell === undefined || area === undefined) return { id: row.dataset['rowid'], height: Math.round(box.height), copy: false };
        const hits = (x: number, y: number): boolean => document.elementFromPoint(x, y)?.closest('button') === copy;
        const middle = area.left + area.width / 2;
        // The tap area is the button's `::after`, set from inside its border.
        const own = getComputedStyle(copy);
        const after = getComputedStyle(copy, '::after');
        const px = (value: string): number => parseFloat(value);
        const tall = area.height - px(own.borderTopWidth) - px(own.borderBottomWidth) - px(after.top) - px(after.bottom);
        const wide = area.width - px(own.borderLeftWidth) - px(own.borderRightWidth) - px(after.left) - px(after.right);
        return {
          id: row.dataset['rowid'],
          height: Math.round(box.height),
          copy: true,
          inside: area.left >= cell.left - 0.5 && area.right <= cell.right + 0.5,
          tap: `${String(wide)}x${String(tall)}`,
          big: tall >= 44 && wide >= 44,
          // The row's first and last whole pixel rows, over the button.
          across: hits(middle, Math.ceil(box.top) + 0.5) && hits(middle, Math.floor(box.bottom) - 0.5),
          right: hits(area.right + 10, area.top + area.height / 2),
        };
      }),
    );
    console.log(`1280 touch, IP rows: ${JSON.stringify(rows)}`);
    expect([...new Set(rows.map((row) => row.height))]).toEqual([44]);
    const tapped = rows.filter((row) => row.copy);
    expect(tapped.length, 'no copy button in a whole row').toBeGreaterThan(0);
    expect(tapped.filter((row) => row.inside !== true).map((row) => row.id), 'a copy button past its cell').toEqual([]);
    expect(tapped.filter((row) => row.big !== true).map((row) => `${String(row.id)} ${String(row.tap)}`), 'a copy button tap area under 44x44').toEqual([]);
    expect(tapped.filter((row) => row.across !== true).map((row) => row.id), "a tap on the row's edge misses the copy button").toEqual([]);
    expect(tapped.filter((row) => row.right !== true).map((row) => row.id), 'a tap 10px right of the copy button misses it').toEqual([]);
    // The host row is the one a badge used to push out.
    expect(tapped.map((row) => row.id)).toContain('observability/node-exporter-7xk2p');
  });

  test('at 1280 under a finger Compact rows is not offered, as rows stay 44px', async ({ page }) => {
    await show(page, 'console-pods');
    await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
    await expect(page.locator('[data-control="density"]')).toBeHidden();
  });
});

/** The points of each row's tick area, 2px inside its corners and edges, that
 *  a press would not reach the tick at: what a finger meets, not the box. */
async function deadTicks(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const dead: string[] = [];
    for (const label of [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid] label')].slice(0, 5)) {
      const box = label.getBoundingClientRect();
      const xs = [box.left + 2, box.left + box.width / 2, box.right - 2];
      const ys = [box.top + 2, box.top + box.height / 2, box.bottom - 2];
      for (const x of xs)
        for (const y of ys) {
          const hit = document.elementFromPoint(x, y);
          if (hit === null || !(hit === label || label.contains(hit)))
            dead.push(`${String(Math.round(x - box.left))},${String(Math.round(y - box.top))} on ${hit?.tagName ?? 'nothing'}`);
        }
    }
    return dead;
  });
}

for (const width of [390, 1280]) {
  test(`at ${String(width)} under a finger every point of the tick's area reaches the tick`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await show(page, 'console-pods');
    await page.locator('#panel tbody tr[data-rowid] label').first().waitFor();
    const dead = await deadTicks(page);
    console.log(`${String(width)}, tick points not reached: ${String(dead.length)}${dead.length ? `\n  ${dead.join('\n  ')}` : ''}`);
    expect(dead).toEqual([]);
  });
}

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

test('at 320 a long list holds every row at the counted height, and its end in one place', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await show(page, 'console-pods-many');
  await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
  const read = (): Promise<{ end: string; heights: number[] }> =>
    page.evaluate(() => {
      const body = document.querySelector('#panel tbody');
      let at = body?.parentElement ?? null;
      while (at !== null && !['auto', 'scroll'].includes(getComputedStyle(at).overflowY)) at = at.parentElement;
      const rows = [...document.querySelectorAll<HTMLElement>('#panel tbody tr[data-rowid]')];
      return {
        end: `${String(Math.round(at?.scrollTop ?? -1))}/${String(rows.length)}`,
        heights: rows.map((row) => Math.round(row.getBoundingClientRect().height)),
      };
    });
  await page.evaluate(() => {
    const body = document.querySelector('#panel tbody');
    let at = body?.parentElement ?? null;
    while (at !== null && !['auto', 'scroll'].includes(getComputedStyle(at).overflowY)) at = at.parentElement;
    if (at !== null) at.scrollTop = at.scrollHeight;
  });
  await page.waitForTimeout(250);
  const box = await page.locator('#panel tbody').boundingBox();
  await page.mouse.move((box?.x ?? 0) + 40, 400);
  const ends: string[] = [];
  const heights = new Set<number>();
  // Further down at the bottom, again and again: each lands where the last did.
  for (let round = 0; round < 6; round += 1) {
    await page.mouse.wheel(0, 400);
    await page.waitForTimeout(250);
    const now = await read();
    ends.push(now.end);
    for (const height of now.heights) heights.add(height);
  }
  console.log(`320, ends: ${ends.join(' ')}, row heights: ${[...heights].join(' ')}`);
  expect([...heights], 'a row is not the height the window counts').toEqual([87]);
  expect(new Set(ends).size, `the end moved: ${ends.join(' ')}`).toBe(1);
});

// The list's own rows and spacers are its height: a text for screen readers that
// escapes its row makes the end run past the last one, once that one is drawn.
for (const scene of ['console-pods-many', 'console-pods', 'console-pods-statuses', 'console-pods-security', 'console-deployments', 'console-ingresses']) {
  test(`${scene}: the list ends at its last row, at every width`, async ({ page }) => {
    const past = (): Promise<number> =>
      page.evaluate(() => {
        const body = document.querySelector('#panel tbody');
        let at = body?.parentElement ?? null;
        while (at !== null && !['auto', 'scroll'].includes(getComputedStyle(at).overflowY)) at = at.parentElement;
        if (body === null || at === null) return -1;
        // The table's box and not the body's: it holds the border under the last row.
        const table = body.closest('table') ?? body;
        const last = table.getBoundingClientRect().bottom - at.clientTop - at.getBoundingClientRect().top + at.scrollTop;
        // Whole pixels: a scroll height is a rounded number, the table's end is not.
        const over = Math.trunc(at.scrollHeight - Math.max(last, at.clientHeight));
        at.scrollTop = at.scrollHeight;
        return over;
      });
    const found: string[] = [];
    for (const width of [320, 390, 820, 1280]) {
      await page.setViewportSize({ width, height: 420 });
      await show(page, scene);
      await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
      const before = await past();
      // The last rows are drawn: nothing stands in for rows after them.
      await expect(page.locator('#panel tbody > tr').last()).toHaveAttribute('data-rowid', /./);
      const after = await past();
      found.push(`${String(width)}: ${String(before)} then ${String(after)}`);
    }
    console.log(`${scene}, px past the last row: ${found.join(', ')}`);
    expect(found).toEqual(['320: 0 then 0', '390: 0 then 0', '820: 0 then 0', '1280: 0 then 0']);
  });
}
