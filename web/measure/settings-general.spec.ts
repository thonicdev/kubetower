import { expect, test, type Locator, type Page } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* -------------------------------------------------------------------------- */
/* Settings › General: the Archive, Tools and Columns cards                   */
/* -------------------------------------------------------------------------- */

/** What is cut, or outside its card, of the cards. */
async function cut(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = [];
    for (const card of document.querySelectorAll<HTMLElement>('[data-archive], [data-settings="tools"], [data-settings="columns"]')) {
      const edge = card.getBoundingClientRect().right;
      if (edge > document.documentElement.clientWidth) out.push('the card is wider than the screen');
      for (const el of card.querySelectorAll<HTMLElement>('*')) {
        const box = el.getBoundingClientRect();
        if (box.width === 0 || el.closest('.sr-only') !== null) continue;
        if (box.right > edge + 0.5) out.push(`outside: ${el.tagName} ${el.textContent.slice(0, 40)}`);
        if (el.tagName !== 'INPUT' && getComputedStyle(el).overflowX !== 'visible' && el.scrollWidth > el.clientWidth + 1)
          out.push(`cut: ${el.tagName} ${el.textContent.slice(0, 40)}`);
      }
    }
    return out;
  });
}

for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)}, nothing of the cards is cut, a pinned image and a long kind included`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const scene of ['settings-node-shell', 'settings-mcp-on', 'settings-columns']) {
      await page.goto(`/?scene=${scene}`);
      await page.locator('[data-archive="ok"]').waitFor();
      await page.locator('[data-settings="tools"]').waitFor();
      expect(await cut(page), scene).toEqual([]);
      expect(await sideways(page), scene).toBe(0);
    }
  });
}

test('the old address of the columns shows their card whole on a low phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 });
  await page.goto('/?scene=settings-columns&at=/settings/columns');
  await page.locator('[data-columns-kind]').first().waitFor();
  await page.locator('[data-settings="mcp"]').waitFor();
  const card = page.locator('[data-settings="columns"]');
  await expect
    .poll(async () => {
      const box = await card.boundingBox();
      return box !== null && box.y >= 0 && box.y + box.height <= 500.5;
    })
    .toBe(true);
});

test('the page stays where it is put while an update downloads', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 });
  await page.goto('/?scene=settings-columns-downloading&at=/settings/columns');
  await page.locator('[data-columns-kind]').first().waitFor();
  const main = page.locator('main');
  const top = () => main.evaluate((e) => e.scrollTop);
  await expect.poll(top).toBeGreaterThan(200);
  await main.hover();
  await page.mouse.wheel(0, -5000);
  await expect.poll(top).toBe(0);
  // Longer than several reads of the download's progress.
  await page.waitForTimeout(3500);
  expect(await top()).toBe(0);
});

test('at 1280, the columns are under the tools, beside the archive', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=settings-columns');
  await page.locator('[data-columns-kind]').first().waitFor();
  const [archive, tools, columns] = await Promise.all(
    ['[data-archive]', '[data-settings="tools"]', '[data-settings="columns"]'].map((card) => page.locator(card).boundingBox()),
  );
  expect(archive?.y).toBe(tools?.y);
  expect(columns?.x).toBe(tools?.x);
  expect(columns?.y).toBeGreaterThan((tools?.y ?? 0) + (tools?.height ?? 0));
});

test.describe('under a finger', () => {
  test.use({ hasTouch: true });

  for (const width of [320, 390]) {
    test(`at ${String(width)}, every control of the cards takes a finger, the fields and buttons drawn 32 px tall`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto('/?scene=settings-columns');
      await page.locator('[data-columns-kind]').first().waitFor();
      await page.locator('[data-settings="mcp"]').waitFor();
      const controls = page.locator(':is([data-archive], [data-settings="tools"], [data-settings="columns"]) :is(button, select, input, a):not([data-detail-tip] *, [type="file"])');
      expect(await controls.count()).toBeGreaterThan(12);
      const faults: string[] = [];
      for (const one of await controls.all()) {
        await one.evaluate((el) => {
          el.scrollIntoView({ block: 'center' });
        });
        faults.push(...(await touchFaults(one)));
      }
      expect(faults).toEqual([]);

      const drawn = async (one: Locator): Promise<number> => Math.round((await one.boundingBox())?.height ?? 0);
      expect(await drawn(page.locator('select[name="retentionDays"] + span'))).toBe(32);
      expect(await drawn(page.locator('input[name="image"]'))).toBe(32);
      for (const name of ['Empty the archive…', 'Export', 'Import…', 'Reset'])
        expect(await drawn(page.getByRole('button', { name, exact: true }).first()), name).toBe(32);
      expect(await sideways(page)).toBe(0);
    });
  }
});
