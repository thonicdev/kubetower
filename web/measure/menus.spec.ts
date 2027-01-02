import { expect, test, type Locator, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* A `⋯` menu is whole wherever its button is, and what cannot be pressed is
 * still read. */

async function openKeys(page: Page, width: number): Promise<void> {
  await page.setViewportSize({ width, height: 800 });
  await page.goto('/?scene=console-extra-redis-thousand&welcome=off');
  await expect(page.getByText('1000 keys in this round')).toBeVisible();
  await expect(page.locator('[data-export-partial]')).toBeVisible();
}

for (const width of [320, 390, 768, 1024, 1280]) {
  test(`the menu of a thousand keys is whole at ${String(width)}, and exports`, async ({ page }) => {
    await openKeys(page, width);
    // At the end of its row, whatever stands before it.
    const end = await page.locator('[data-exports="Export keys"]').evaluate((e) => {
      const row = e.parentElement!;
      return row.getBoundingClientRect().right - Number.parseFloat(getComputedStyle(row).paddingRight) - e.getBoundingClientRect().right;
    });
    expect(Math.abs(end)).toBeLessThanOrEqual(2);
    await page.getByRole('button', { name: 'Export keys' }).click();
    const menu = page.getByRole('menu', { name: 'Export keys' });
    // What a person can press is what is drawn on top, at each corner.
    const hidden = await menu.evaluate((panel) => {
      const box = panel.getBoundingClientRect();
      return [
        [box.left + 4, box.top + 4],
        [box.right - 4, box.top + 4],
        [box.left + 4, box.bottom - 4],
        [box.right - 4, box.bottom - 4],
      ].filter(([x = 0, y = 0]) => !panel.contains(document.elementFromPoint(x, y)));
    });
    expect(hidden, 'corners of the menu that are cut or covered').toEqual([]);
    expect(await sideways(page)).toBeLessThanOrEqual(0);
    const download = page.waitForEvent('download');
    await menu.getByRole('menuitem', { name: 'Export CSV' }).click({ timeout: 2_000 });
    expect((await download).suggestedFilename()).toMatch(/\.csv$/);
  });
}

// The button at the very left of the page, where no toolbar puts it today.
test('a menu whose button is at the left edge of the page opens inside it', async ({ page }) => {
  await openKeys(page, 1280);
  await page.locator('[data-exports="Export keys"]').evaluate((e) => {
    e.style.marginLeft = '0';
    e.parentElement!.style.flexDirection = 'column';
    e.parentElement!.style.alignItems = 'flex-start';
  });
  await page.getByRole('button', { name: 'Export keys' }).click();
  const [menu, main] = [await page.getByRole('menu').boundingBox(), await page.locator('main').boundingBox()];
  expect((menu?.x ?? 0) - (main?.x ?? 0)).toBeGreaterThanOrEqual(7);
  await page.getByRole('menuitem', { name: 'Export CSV' }).click({ timeout: 2_000, trial: true });
});

/** The contrast of its words on what is behind them, each opacity above counted. */
async function read(one: Locator): Promise<{ contrast: number; frame: string; edge: string; word: string }> {
  return one.evaluate((e) => {
    const pen = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const chain: Element[] = [];
    for (let at: Element | null = e; at !== null; at = at.parentElement) chain.unshift(at);
    const paint = (word: boolean): number[] => {
      pen.globalAlpha = 1;
      pen.clearRect(0, 0, 1, 1);
      let alpha = 1;
      for (const at of chain) {
        const style = getComputedStyle(at);
        alpha *= Number(style.opacity);
        pen.globalAlpha = alpha;
        pen.fillStyle = style.backgroundColor;
        pen.fillRect(0, 0, 1, 1);
      }
      if (word) {
        pen.fillStyle = getComputedStyle(e).color;
        pen.fillRect(0, 0, 1, 1);
      }
      return [...pen.getImageData(0, 0, 1, 1).data.slice(0, 3)];
    };
    const light = (rgb: number[]): number => {
      const [r = 0, g = 0, b = 0] = rgb.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const [word, back] = [light(paint(true)), light(paint(false))];
    const style = getComputedStyle(e);
    return { contrast: (Math.max(word, back) + 0.05) / (Math.min(word, back) + 0.05), frame: style.borderTopStyle, edge: style.borderTopColor, word: style.color };
  });
}

test('a disabled button is read, and is not taken for one that can be pressed', async ({ page }) => {
  await openKeys(page, 1280);
  const refresh = page.locator('main').getByRole('button', { name: 'Refresh' }).first();
  const can = await read(refresh);
  await refresh.evaluate((e: HTMLButtonElement) => { e.disabled = true; });
  const cannot = await read(refresh);
  expect(cannot.contrast).toBeGreaterThanOrEqual(4.5);
  expect([can.frame, cannot.frame]).toEqual(['solid', 'dashed']);
  // Told from it at a glance, the plain one too: by its frame and by its words.
  expect(cannot.edge).not.toBe(can.edge);
  expect(cannot.word).not.toBe(can.word);

  // The one that cannot be taken back, before its count is typed.
  await page.goto('/?scene=dialog-typed');
  const commit = page.getByRole('dialog').getByRole('button', { name: 'Delete this pod' });
  await expect(commit).toBeDisabled();
  const off = await read(commit);
  expect(off).toEqual(cannot);
  await page.getByRole('dialog').getByRole('textbox').fill('1');
  await expect(commit).toBeEnabled();
  const on = await read(commit);
  expect(on.contrast).toBeGreaterThanOrEqual(4.5);
  expect(on.frame).toBe('solid');
  expect(on.word).not.toBe(off.word);
});

test('a disabled item of a menu is read, and is not taken for one that can be pressed', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/?scene=console-pods-arranged');
  await expect(page.locator('[data-row-menu]')).toHaveCount(5);
  // The server refuses every verb of the row.
  await page.evaluate(() => {
    const ask = window.fetch;
    window.fetch = async (...of) => {
      const answer = await ask(...of);
      const text = await answer.text();
      return new Response(text.replaceAll('"permitted":true', '"permitted":false'), { status: answer.status, headers: answer.headers });
    };
  });
  await page.locator('tbody tr').nth(1).click({ button: 'right' });
  const [open, evict] = [page.getByRole('menuitem', { name: 'Open' }), page.getByRole('menuitem', { name: 'Evict' })];
  await expect(evict).toHaveAttribute('aria-disabled', 'true');
  const [can, cannot] = [await read(open), await read(evict)];
  expect(cannot.contrast).toBeGreaterThanOrEqual(4.5);
  expect(cannot.word).not.toBe(can.word);
});

/** The window of a tile's icon, with no background color picked. */
async function openIcon(page: Page): Promise<void> {
  await page.goto('/?scene=names&at=%2F');
  const tile = page.locator('#rail a[data-cluster]').first();
  await tile.waitFor();
  await tile.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Change color and icon' }).click();
  await page.locator('[data-editor]').getByRole('button', { name: 'Customize icon…' }).click();
  const icon = page.getByRole('dialog', { name: /^Icon for / });
  await icon.waitFor();
  await icon.getByTitle("The style's own colors").first().click();
}

/** What tells a button that cannot be pressed: its frame, its words, its cursor. */
async function look(one: Locator): Promise<string[]> {
  return one.evaluate((e) => {
    const style = getComputedStyle(e);
    return [style.borderTopStyle, style.borderTopColor, style.color, style.cursor, style.opacity];
  });
}

test('the shell of a pod whose containers wait is drawn disabled, its menu too', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const [shell, menu] = [page.getByRole('button', { name: 'Shell', exact: true }), page.getByRole('button', { name: 'Shell menu' })];
  await page.goto('/?scene=console-pods-open&welcome=off');
  await expect(shell).toBeEnabled();
  const can = await look(shell);
  await page.addInitScript(() => {
    const text = Response.prototype.text;
    const waiting = async (of: Response): Promise<string> => (await text.call(of)).replaceAll('"state":"running"', '"state":"waiting"');
    Response.prototype.text = function () { return waiting(this); };
    Response.prototype.json = async function () { return JSON.parse(await waiting(this)) as unknown; };
  });
  await page.reload();
  await expect(shell).toBeDisabled();
  const cannot = await look(shell);
  expect([can[0], cannot[0], cannot[3], cannot[4]]).toEqual(['solid', 'dashed', 'not-allowed', '1']);
  expect(cannot[1]).not.toBe(can[1]);
  expect(await look(menu)).toEqual(cannot);
  // Nor under the pointer.
  await shell.hover({ force: true });
  expect(await look(shell)).toEqual(cannot);
});

test('the choice made in a disabled group is still told from the others', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await openIcon(page);
  const group = page.getByRole('radiogroup', { name: /^Background fill/ });
  const [chosen, other] = [group.getByRole('radio', { checked: true }), group.getByRole('radio', { checked: false }).first()];
  await expect(chosen).toBeDisabled();
  const [one, two] = [await look(chosen), await look(other)];
  expect([one[0], two[0]]).toEqual(['dashed', 'dashed']);
  expect(one[1]).not.toBe(two[1]);
});
