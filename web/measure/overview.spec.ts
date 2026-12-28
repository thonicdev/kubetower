import { expect, test } from '@playwright/test';
import { px, show } from './layoutkit';

/** The page's three lists, and the column of each that takes the rest. */
const OVERVIEW_TABLES = [
  { label: 'Workloads not in the state they declare', rest: 3 },
  { label: 'Containers that keep exiting', rest: 1 },
  { label: 'Recent warning events', rest: 4 },
] as const;

for (const width of [820, 1024, 1280, 1440, 1920]) {
  test(`the lists of the page fit at ${String(width)}px, each row on one line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=overview-long');
    for (const { label, rest } of OVERVIEW_TABLES) {
      const table = page.locator(`table[aria-label="${label}"]`);
      await table.locator('tbody tr').first().waitFor();
      const seen = await table.evaluate((one, at) => {
        const cell = one.querySelectorAll('tbody tr:first-child td')[at];
        return {
          over: (one.parentElement?.scrollWidth ?? 0) - (one.parentElement?.clientWidth ?? 0),
          share: (cell?.getBoundingClientRect().width ?? 0) / one.getBoundingClientRect().width,
          rows: [...one.querySelectorAll('tbody tr')].map((row) => Math.round(row.getBoundingClientRect().height)),
          // What is cut says the whole of it on hover.
          silent: [...one.querySelectorAll('tbody td *')]
            .filter((el) => el.scrollWidth > el.clientWidth + 1 && el.clientWidth > 1 && getComputedStyle(el).textOverflow === 'ellipsis')
            .filter((el) => el.closest('[title]') === null && el.parentElement?.querySelector('[title]') === null)
            .map((el) => el.textContent),
        };
      }, rest);
      expect(seen.over, label).toBeLessThanOrEqual(0);
      expect(seen.share, `${label}: the column that takes the rest`).toBeGreaterThanOrEqual(0.25);
      expect(Math.max(...seen.rows), label).toBeLessThanOrEqual(40);
      expect(seen.silent, label).toEqual([]);
    }
  });
}

test('at 1280x800 the first rows of what is wrong and of what restarts are on screen, side by side', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/?scene=overview');
  const first = (label: string) => page.locator(`table[aria-label="${label}"] tbody tr`).first();
  await first('Containers that keep exiting').waitFor();
  const wrong = await first('Workloads not in the state they declare').boundingBox();
  const restarting = await first('Containers that keep exiting').boundingBox();
  if (wrong === null || restarting === null) throw new Error('a list is not drawn');
  expect(wrong.y + 3 * wrong.height).toBeLessThan(800);
  expect(Math.abs(wrong.y - restarting.y)).toBeLessThanOrEqual(1);
  expect(restarting.x).toBeGreaterThan(wrong.x + wrong.width);
});

test('two objects of one name are told apart at 1280px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/?scene=overview-long');
  const row = page.locator('table[aria-label="Workloads not in the state they declare"] tbody tr').first();
  await expect(row.locator('td').nth(2)).toContainText('payments');
  const scopes = await page.locator('table[aria-label="Containers that keep exiting"] tbody td:nth-child(2) > span > span:last-child > *').evaluateAll((all) =>
    all.map((one) => ({ text: one.textContent, shown: one.clientWidth, full: one.scrollWidth })),
  );
  expect(scopes).toHaveLength(4);
  // Whole, or some five letters of it.
  expect(scopes.filter((one) => one.shown < Math.min(one.full, 32))).toEqual([]);
});

/* -------------------------------------------------------------------------- */
/* 14 — an unmeasured `used` stays inside its tile                           */
/* -------------------------------------------------------------------------- */

/**
 * The dashboard of a cluster with **no metrics backend at all**, at 1280px.
 * Every `used` under a capacity ring is then a reading the server could not
 * take, and it arrives carrying its sentence — the longest of them a hundred
 * characters. jsdom lays nothing out, so `Panels.test.tsx` cannot see where
 * that sentence ends; this measures it.
 *
 * The number is each descendant's box against its tile's, with half a pixel for
 * sub-pixel rounding: nothing the tile draws may start before its left edge or
 * end past its right one.
 */
test('every capacity tile keeps its content inside it when nothing measured its usage, at 1280px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.goto('/?scene=overview-unmeasured');
  await page.waitForSelector('[data-capacity]');

  const tiles = await page.locator('[data-capacity]').evaluateAll((nodes) =>
    nodes.map((tile) => {
      const box = tile.getBoundingClientRect();
      let worst = { past: 0, what: '' };
      for (const inner of Array.from(tile.querySelectorAll('*'))) {
        const own = inner.getBoundingClientRect();
        if (own.width === 0 && own.height === 0) continue;
        const past = Math.max(own.right - box.right, box.left - own.left);
        if (past > worst.past) worst = { past, what: (inner.textContent ?? inner.tagName).slice(0, 60) };
      }
      return { label: (tile as HTMLElement).dataset.capacity ?? '?', width: box.width, ...worst };
    }),
  );

  expect(tiles.length, 'three capacity tiles: CPU, Memory, Pods').toBe(3);
  for (const tile of tiles) {
    expect(
      tile.past,
      `${tile.label}: "${tile.what}" runs ${px(tile.past)} past its ${px(tile.width)} tile`,
    ).toBeLessThanOrEqual(0.5);
  }
});

/**
 * The right-click menu sits on a scrim, and Tab cycles inside it. The one way
 * out: with a save hung, a control that disables itself drops focus to the
 * body in Chromium, and Tab from the body walks behind the scrim. jsdom keeps focus on a disabled button, so only a real
 * engine shows it.
 *
 * The nameplate is written from two places. **The
 * menu**: a color is written at once and the menu stays, so with the POST
 * hung twelve Tabs and twelve Shift+Tabs (more than its stops) never leave it,
 * Reset says pending without leaving the order, and Escape still closes it.
 * **The Customize dialog**: Save keeps the keyboard and says pending while the
 * POST hangs, and Escape still closes the dialog - the console's `Dialog`,
 * which by design traps nothing, so only those two are asserted there.
 */
test('the tile menu and its dialog keep the keyboard while a save is pending, and Escape still closes them', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=names&at=%2F');
  const tile = page.locator('#rail a[data-cluster]').first();
  await tile.waitFor();
  // The save that never lands: the scene answers from `window.fetch`, so the
  // hang goes there too.
  await page.evaluate(() => {
    const answered = window.fetch.bind(window);
    window.fetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      if (init?.method === 'POST' && url.includes('/api/preferences/rail/nameplate')) {
        document.body.dataset['nameplatePosted'] = String(Number(document.body.dataset['nameplatePosted'] ?? '0') + 1);
        return new Promise<Response>(() => undefined);
      }
      return answered(input, init);
    };
  });

  // The menu: a color, written at once, with the POST hung.
  // The tile's menu, then its color and icon item: the editor.
  await tile.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Change color and icon' }).click();
  const menu = page.locator('[data-editor]');
  await menu.waitFor();
  await menu.locator('[role="radiogroup"] [role="radio"]').nth(4).click();
  await page.waitForFunction(() => document.body.dataset['nameplatePosted'] === '1');
  await page.waitForTimeout(100);

  const inside = (selector: string): Promise<{ inside: boolean; at: string }> =>
    page.evaluate((within) => {
      const box = document.querySelector(within);
      const at = document.activeElement;
      return {
        inside: box !== null && at !== null && box.contains(at),
        at: at === null ? 'nothing' : `${at.tagName} ${at.getAttribute('aria-label') ?? at.textContent ?? ''}`.trim(),
      };
    }, selector);
  expect((await inside('[data-editor]')).inside, 'the menu lost the keyboard when the save started').toBe(true);
  for (const key of ['Tab', 'Shift+Tab']) {
    for (let press = 1; press <= 12; press += 1) {
      await page.keyboard.press(key);
      const where = await inside('[data-editor]');
      expect(where.inside, `${key} ${String(press)} left the menu for ${where.at}`).toBe(true);
    }
  }
  // Pending is said to a reader, without taking Reset out of the order.
  await expect(menu.getByRole('button', { name: 'Reset icon' })).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);

  // The dialog: a style picked and saved, with the POST hung.
  // The tile's menu, then its color and icon item: the editor.
  await tile.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Change color and icon' }).click();
  await menu.waitFor();
  await menu.getByRole('button', { name: 'Customize icon…' }).click();
  const dialog = page.getByRole('dialog', { name: /^Icon for / });
  await dialog.waitFor();
  await dialog.locator('[data-icon-style="kt-pod"]').click();
  const save = dialog.getByRole('button', { name: 'Save' });
  await save.focus();
  await page.keyboard.press('Enter');
  await page.waitForFunction(() => document.body.dataset['nameplatePosted'] === '2');
  await page.waitForTimeout(100);
  expect(
    await save.evaluate((button) => button === document.activeElement),
    'Save lost the keyboard when the save started',
  ).toBe(true);
  await expect(save).toHaveAttribute('aria-disabled', 'true');
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
});

/* -------------------------------------------------------------------------- */
/* 22 — a metrics source with nothing to say draws nothing                   */
/* -------------------------------------------------------------------------- */

/**
 * An Overview with a Prometheus that answers
 * and holds neither container nor pod cgroup cAdvisor series, no
 * metrics-server, and a cluster the server judged well. `overview-quiet` carries
 * that payload's own `history`, `top` and `allWell`. In a real browser, at
 * 1440px: no *Over time* section, no *Most
 * used* panel, no all-well pill - and the head still ends on the Capacity
 * rings, with the nodes pill beside the name.
 */
test('the quiet overview draws no history, no leaderboard and no all-well pill, at 1440px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/?scene=overview-quiet');
  await page.waitForSelector('table[aria-label="Recent warning events"] tbody tr');

  const headings = await page.locator('#page h2').allTextContents();
  expect(headings.map((text) => text.trim())).not.toContain('Over time');
  expect(headings.map((text) => text.trim())).not.toContain('Most used');
  expect(headings.map((text) => text.trim())).toContain('Capacity');
  await expect(page.locator('[data-capacity]')).toHaveCount(3);

  const text = (await page.locator('#page').textContent()) ?? '';
  for (const filler of ['Nothing to chart', 'Nothing here', 'not a claim', 'nothing needs acting on', 'no pod cgroup']) {
    expect(text, `the page still says "${filler}"`).not.toContain(filler);
  }
  await expect(page.locator('#page a', { hasText: '3 of 3 nodes ready' })).toBeVisible();
});

/**
 * A tile that opens stretches its open control over itself, so a click anywhere
 * opens it. The chips and the detail sit above that box: their hover sentences
 * are information (an Argo CD condition, where a Redis reading came from), so
 * the pointer must land on them and not on the link.
 */
test("a tile's chips answer the pointer, and a click on them still opens the tile", async ({ page }) => {
  await show(page, 'tiles');
  const chip = page.locator('[data-tile-second] [data-pill]');
  const detail = page.locator('[data-tile-detail] [title]');
  for (const target of [chip, detail]) {
    const box = await target.boundingBox();
    expect(box).not.toBeNull();
    if (box === null) return;
    const hit = await page.evaluate(
      ([x, y]) => {
        const element = document.elementFromPoint(x ?? 0, y ?? 0);
        return element?.closest('[title]')?.getAttribute('title') ?? null;
      },
      [box.x + box.width / 2, box.y + box.height / 2],
    );
    expect(hit).toBe(await target.getAttribute('title'));
    // Playwright's own check: no other element intercepts the pointer.
    await target.hover({ timeout: 2_000 });
  }
  const opened = page.locator('[data-opened]');
  await chip.click({ timeout: 2_000 });
  await expect(opened).toHaveAttribute('data-opened', '1');
  await page.getByRole('button', { name: 'cilium' }).click();
  await expect(opened).toHaveAttribute('data-opened', '2');
});

// Ten rows of an attention list are read at a glance: a row is one line on a
// desktop and two on a phone, and what says how bad it is - the object, its
// count, its age - is whole. What is wrong with a workload wraps on a phone,
// where nothing can be hovered to read the rest: four lines at most here.
for (const [width, high, wrapped] of [
  [1280, 40, 40],
  [390, 60, 110],
] as const) {
  test(`a row of the attention lists stays short at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=overview-long');
    for (const [label, tallest] of [['Workloads not in the state they declare', wrapped], ['Containers that keep exiting', high]] as const) {
      const table = page.locator(`table[aria-label="${label}"]`);
      await table.locator('tbody tr').first().waitFor();
      const rows = await table.locator('tbody tr').evaluateAll((all) => all.map((row) => Math.round(row.getBoundingClientRect().height)));
      expect(Math.max(...rows), `${label}: ${rows.join(', ')}`).toBeLessThanOrEqual(tallest);
      const last = await table.locator('tbody tr').evaluateAll((all) =>
        all.flatMap((row) => [...row.querySelectorAll('td:last-child, td [data-tone]')]).filter((el) => el.scrollWidth > el.clientWidth + 1 && el.clientWidth > 8).map((el) => el.textContent),
      );
      expect(last, label).toEqual([]);
      // And no cell is drawn over the next one.
      const over = await table.locator('tbody td').evaluateAll((all) =>
        all.flatMap((cell) => {
          // The text and not the boxes: a word runs out of a box that is itself in its place.
          const out: string[] = [];
          const walk = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
          for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
            const range = document.createRange();
            range.selectNodeContents(node);
            let right = range.getBoundingClientRect().right;
            for (let box = node.parentElement; box !== null && cell.contains(box); box = box.parentElement) {
              if (getComputedStyle(box).overflowX !== 'visible') right = Math.min(right, box.getBoundingClientRect().right);
            }
            if (right > cell.getBoundingClientRect().right + 1) out.push(node.textContent ?? '');
          }
          return out;
        }),
      );
      expect(over, label).toEqual([]);
    }
    // A reason is cut only where there is no room for it.
    const reason = page.locator('span[title="OOMKilled"]').first();
    expect(await reason.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  });
}

// On a narrower phone the names give way first: why it restarts is still read.
for (const width of [320, 360]) {
  test(`a restart keeps its reason at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=overview');
    const reasons = page.locator('table[aria-label="Containers that keep exiting"] tr[data-init="false"] span[title="OOMKilled"]');
    await reasons.first().waitFor();
    const drawn = await reasons.evaluateAll((all) => all.map((el) => el.clientWidth));
    expect(Math.min(...drawn), drawn.join(', ')).toBeGreaterThanOrEqual(56);
  });
}

// A phone has no hover: a message is cut on the page, and whole on its object's.
test('a warning stays on three lines at 390x844, with the way to its object', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=overview');
  const rows = page.locator('table[aria-label="Recent warning events"] tbody tr');
  await rows.first().waitFor();
  const seen = await rows.evaluateAll((all) => all.map((row) => ({ high: Math.round(row.getBoundingClientRect().height), link: row.querySelector('a')?.getAttribute('href') ?? '' })));
  expect(Math.max(...seen.map((row) => row.high))).toBeLessThanOrEqual(80);
  expect(seen.filter((row) => !row.link.startsWith('/c/'))).toEqual([]);
});

test('two warnings about pods of one name differ on a phone, by their namespace and their count', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=overview-opened');
  const rows = page.locator('table[aria-label="Recent warning events"] tbody tr').filter({ hasText: 'ledger-api-7d9f8b6c4-x2k9p' });
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0).getByRole('link', { name: 'payments' })).toBeVisible();
  await expect(rows.nth(1).getByRole('link', { name: 'warehouse' })).toBeVisible();
  await expect(rows.nth(0).getByText('41', { exact: true })).toBeVisible();
  await expect(rows.nth(1).getByText('3', { exact: true })).toBeVisible();
});

for (const width of [320, 390, 1280]) {
  test(`a long node name moves nothing sideways, and a warning with no page is whole, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=overview-opened');
    const row = page.locator('table[aria-label="Recent warning events"] tbody tr').filter({ hasText: 'Certificate/ledger-tls' });
    await row.waitFor();
    const main = await page.locator('#page').evaluate((el) => ({ over: el.scrollWidth - el.clientWidth }));
    expect(main.over).toBeLessThanOrEqual(0);
    const list = page.locator('table[aria-label="Recent warning events"]');
    expect(await list.evaluate((el) => (el.parentElement?.scrollWidth ?? 0) - (el.parentElement?.clientWidth ?? 0))).toBeLessThanOrEqual(0);
    // A count of six digits is whole beside a long namespace and a long reason.
    const count = await list.getByText('123456', { exact: true }).evaluate((el) => {
      const cell = el.closest('td')?.getBoundingClientRect();
      const at = el.getBoundingClientRect();
      const table = el.closest('table')?.getBoundingClientRect();
      return { cell: at.right - (cell?.right ?? 0), table: at.right - (table?.right ?? 0) };
    });
    expect(count.cell).toBeLessThanOrEqual(0.5);
    expect(count.table).toBeLessThanOrEqual(0.5);
    const said = row.getByText('order is in "invalid" state');
    const box = await said.evaluate((el) => ({ over: el.scrollWidth - el.clientWidth, line: getComputedStyle(el).textOverflow }));
    expect(box.over).toBeLessThanOrEqual(0);
    expect(box.line).not.toBe('ellipsis');
    // Nothing of a kind's name is cut either.
    const kinds = await page.locator('#page [data-kind] .truncate').evaluateAll((all) => all.filter((el) => el.scrollWidth > el.clientWidth).map((el) => el.textContent));
    expect(kinds).toEqual([]);
  });
}

test.describe('without a mouse', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test('a message cut on the page is read whole on the page of its object', async ({ page }) => {
    await page.goto('/?scene=overview-opened');
    const row = page.locator('table[aria-label="Recent warning events"] tbody tr').nth(1);
    const cut = row.locator('span[title^="0/3 nodes"]');
    await cut.waitFor();
    const whole = (await cut.getAttribute('title')) ?? '';
    expect(await cut.evaluate((el) => el.scrollWidth - el.clientWidth), 'nothing was cut').toBeGreaterThan(0);
    await row.getByRole('link').first().tap();
    await page.getByRole('tab', { name: 'Activity' }).tap();
    const said = page.getByText(whole, { exact: true });
    await said.scrollIntoViewIfNeeded();
    const box = await said.evaluate((el) => ({ over: el.scrollWidth - el.clientWidth, right: el.getBoundingClientRect().right, clip: getComputedStyle(el).textOverflow }));
    expect(box.over).toBeLessThanOrEqual(0);
    expect(box.right).toBeLessThanOrEqual(390);
    expect(box.clip).not.toBe('ellipsis');
    // One of several lines opens under a finger.
    const folded = page.locator('[data-folded-message]').first();
    await folded.locator('summary').tap();
    await expect(folded.getByText('mount.nfs: access denied by server').last()).toBeVisible();
  });
});

test('a stacked row keeps its headings for a screen reader, and Tab takes its name first', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=overview');
  const table = page.getByRole('table', { name: 'Workloads not in the state they declare' });
  const row = table.locator('tbody tr').first();
  await row.waitFor();
  await expect(table.getByRole('columnheader')).toHaveText(['Kind', 'Namespace', 'Name', 'What', 'Since']);
  await row.getByRole('link', { name: 'ledger-api' }).focus();
  await page.keyboard.press('Tab');
  await expect(row.getByRole('link', { name: 'payments' })).toBeFocused();
});

test('no table of the overview is wider than its panel at 390x844', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=overview');
  for (const { label } of OVERVIEW_TABLES) {
    const table = page.locator(`table[aria-label="${label}"]`);
    await table.locator('tbody tr').first().waitFor();
    const over = await table.evaluate((one) => (one.parentElement?.scrollWidth ?? 0) - (one.parentElement?.clientWidth ?? 0));
    expect(over, label).toBeLessThanOrEqual(0);
  }
});

test('a long name of Most used never runs under its reading at 390x844', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=overview');
  const names = page.locator('ol li > span:first-child');
  await names.filter({ hasText: 'payments/ledger-api-7d9f8b6c4-jj7lp' }).first().waitFor();
  for (const name of await names.all()) {
    expect(await name.evaluate((one) => one.scrollWidth - one.clientWidth), await name.innerText()).toBeLessThanOrEqual(0);
  }
});
