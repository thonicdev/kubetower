import { expect, test, type Page } from '@playwright/test';
import { px, show } from './layoutkit';

/**
 * Custom columns (#232) at a desktop's width and a phone's: the Columns menu,
 * with its Extra group, the extension's badge and the rename field, stays on
 * the screen; the field picker puts the tree and the choice side by side at
 * 1280 and one under the other at 390. Nothing scrolls the page sideways.
 */

const WIDTHS = [
  { width: 1280, height: 800 },
  { width: 390, height: 844 },
];

const CONTAINERS = '.spec.template.spec.containers';

interface Box {
  left: number;
  right: number;
  top: number;
  bottom: number;
  width: number;
}

async function box(page: Page, selector: string): Promise<Box> {
  const found = await page.locator(selector).first().boundingBox();
  if (found === null) throw new Error(`${selector} is not drawn`);
  return { left: found.x, right: found.x + found.width, top: found.y, bottom: found.y + found.height, width: found.width };
}

async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
}

async function overflowOf(page: Page, selector: string): Promise<number> {
  return page.evaluate((one) => {
    const element = document.querySelector(one);
    if (!(element instanceof HTMLElement)) throw new Error(`no ${one}`);
    return element.scrollWidth - element.clientWidth;
  }, selector);
}

for (const viewport of WIDTHS) {
  const where = `${String(viewport.width)}px`;

  test(`the Columns menu with an Extra group stays on the screen at ${where}`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await show(page, 'columns-deployments-extra');
    await page.waitForSelector('text=ledger-api');
    await page.getByRole('button', { name: 'Columns', exact: true }).click();
    await page.waitForSelector('[data-extra-columns] [data-origin]');

    const menu = await box(page, '[data-column-menu]');
    expect(menu.left, `${where}: the menu starts ${px(menu.left)} off the left edge`).toBeGreaterThanOrEqual(0);
    expect(menu.right, `${where}: the menu ends at ${px(menu.right)}`).toBeLessThanOrEqual(viewport.width);
    expect(await overflowOf(page, '[data-column-menu]'), `${where}: the menu scrolls sideways`).toBeLessThanOrEqual(0);

    const badge = await box(page, '[data-extra-columns] [data-origin]');
    const pencil = await box(page, '[data-extra-columns] [data-rename]');
    expect(badge.right, `${where}: the extension's badge runs under its pencil`).toBeLessThanOrEqual(pencil.left + 0.5);
    expect(pencil.right, `${where}: the pencil is cut by the menu`).toBeLessThanOrEqual(menu.right);

    // The name becomes a field, and the row still fits.
    await page.locator('[data-extra-columns] [data-rename]').click();
    const field = await box(page, '[data-extra-columns] [data-rename-field]');
    expect(field.width, `${where}: the rename field is ${px(field.width)} wide`).toBeGreaterThanOrEqual(60);
    expect(field.right, `${where}: the rename field runs past the menu`).toBeLessThanOrEqual(menu.right);
    expect(await overflowOf(page, '[data-column-menu]'), `${where}: renaming widens the menu`).toBeLessThanOrEqual(0);
    expect(await sideways(page), `${where}: the page scrolls sideways`).toBeLessThanOrEqual(0);
  });

  test(`the field picker at ${where}: side by side, or one under the other on a phone`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await show(page, 'columns-deployments');
    await page.waitForSelector('text=ledger-api');
    await page.getByRole('button', { name: 'Columns', exact: true }).click();
    await page.locator('[data-add-column]').click();
    await page.waitForSelector('[data-field-picker] [role=tree]');
    await page.getByRole('searchbox', { name: 'Search fields' }).fill('pull');
    await page.locator(`[data-field="${CONTAINERS}[*].imagePullPolicy"]`).click();
    await page.waitForSelector('[data-field-choice] [data-render]');

    const dialog = await box(page, '[role="dialog"]');
    const tree = await box(page, '[data-field-picker] [role=tree]');
    const choice = await box(page, '[data-field-choice]');
    expect(dialog.width, `${where}: the dialog is ${px(dialog.width)} wide`).toBeLessThanOrEqual(viewport.width - 32 + 0.5);
    if (viewport.width >= 640) {
      expect(choice.left, `${where}: the choice is not beside the tree`).toBeGreaterThanOrEqual(tree.right);
      expect(choice.top, `${where}: the choice is not level with the tree`).toBeLessThan(tree.bottom);
    } else {
      expect(choice.top, `${where}: the choice is not under the tree`).toBeGreaterThanOrEqual(tree.bottom - 1);
      expect(choice.width, `${where}: the choice is ${px(choice.width)} wide, not the dialog's width`).toBeGreaterThan(dialog.width - 64);
    }
    // Every rendering and its shape example on one line, inside the choice.
    for (const render of ['value', 'count', 'present', 'per-container']) {
      const row = await box(page, `[data-render="${render}"]`);
      expect(row.right, `${where}: ${render} runs past the choice`).toBeLessThanOrEqual(choice.right + 0.5);
    }
    expect(await overflowOf(page, '[role="dialog"]'), `${where}: the dialog scrolls sideways`).toBeLessThanOrEqual(0);
    expect(await sideways(page), `${where}: the page scrolls sideways`).toBeLessThanOrEqual(0);
  });
}

test('a CRD’s printer columns are listed first, each row whole, at 1280px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await show(page, 'columns-certificates');
  await page.waitForSelector('text=storefront');
  await page.getByRole('button', { name: 'Columns', exact: true }).click();
  await page.locator('[data-add-column]').click();
  await page.waitForSelector('[data-printer-columns]');
  const printers = await box(page, '[data-printer-columns]');
  const tree = await box(page, '[data-field-picker] [role=tree]');
  expect(printers.bottom, 'the printer columns are not above the fields').toBeLessThanOrEqual(tree.top);
  const add = await box(page, '[data-add-printer=".spec.issuerRef.name"]');
  expect(add.right, 'the Add button runs past its list').toBeLessThanOrEqual(printers.right);
});
