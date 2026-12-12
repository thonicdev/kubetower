import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* The Applications switch (#520)                                             */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=settings-applications-off|on` and `?scene=console-menu-apps-off|on`,
 * at 1280 and 390 in the dark theme: the switch in Settings › General, and the
 * menu without and with its Applications entry. `APPS_SWITCH_SHOTS=<dir>`
 * writes the captures.
 */

test.use({ colorScheme: 'dark' });

const SHOTS = process.env['APPS_SWITCH_SHOTS'];

async function open(page: Page, scene: string, width: number, ready: string): Promise<void> {
  await page.setViewportSize({ width, height: 900 });
  await page.goto(`/?scene=${scene}`);
  await page.waitForSelector(ready);
}

async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => {
    const doc = document.scrollingElement as HTMLElement;
    return doc.scrollWidth - doc.clientWidth;
  });
}

async function shot(page: Page, name: string): Promise<void> {
  if (SHOTS !== undefined) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
}

/** Opens the menu where the width keeps it behind its button. */
async function showMenu(page: Page): Promise<void> {
  if (await page.locator('#menu').isVisible()) return;
  await page.getByRole('button', { name: /menu|kinds/i }).first().click();
  await expect(page.locator('#menu')).toBeVisible();
}

for (const width of [1280, 390]) {
  for (const on of [false, true]) {
    const state = on ? 'on' : 'off';

    test(`Settings › General, the switch ${state} at ${String(width)}`, async ({ page }) => {
      await open(page, `settings-applications-${state}`, width, '[data-settings="applications"]');
      const tile = page.locator('[data-settings="applications"]');
      await expect(tile.getByRole('switch', { name: 'Applications' })).toHaveAttribute('aria-checked', String(on));
      await expect(tile.locator('[data-applications-state]')).toHaveText(on ? 'On' : 'Off');
      await expect(tile.locator('p')).toHaveCount(0);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      // The page scrolls inside its own panel: the tile is brought into view.
      await tile.scrollIntoViewIfNeeded();
      await shot(page, `${String(width)}-settings-applications-${state}`);
    });

    test(`the menu ${on ? 'with' : 'without'} Applications at ${String(width)}`, async ({ page }) => {
      await open(page, `console-menu-apps-${state}`, width, '#page');
      await showMenu(page);
      await expect(page.locator('#menu [data-group="cluster"]')).toBeVisible();
      await expect(page.locator('#menu [data-group="apps"]')).toHaveCount(on ? 1 : 0);
      expect(await sideways(page)).toBeLessThanOrEqual(0);
      await shot(page, `${String(width)}-menu-${on ? 'with' : 'without'}-applications`);
    });
  }
}
