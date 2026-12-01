// Custom columns (#232): the Deployments list, its Columns menu and the field
// picker, a CRD's printer columns, and an extension's column in the menu's
// Extra group. Fictional data, from `columns.fixture.ts`.
//
//     pnpm measure                      (in another terminal, serves 5847)
//     node measure/shot-columns.mjs <out-dir>
import { chromium } from '@playwright/test';

const [out] = process.argv.slice(2);
if (out === undefined) {
  console.error('usage: node measure/shot-columns.mjs <out-dir>');
  process.exit(2);
}
const base = 'http://127.0.0.1:5847/';
const browser = await chromium.launch();

async function settle(page) {
  await page.mouse.move(1, 1);
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(300);
}

async function shoot(page, name) {
  await settle(page);
  await page.screenshot({ path: `${out}/${name}.png` });
  console.log(`${out}/${name}.png`);
}

const columns = (page) => page.getByRole('button', { name: 'Columns', exact: true });

async function addField(page, query, path, render, heading) {
  const search = page.getByRole('searchbox', { name: 'Search fields' });
  await search.fill(query);
  await page.locator(`[data-field="${path}"]`).click();
  await page.locator('[data-field-choice] label', { hasText: render }).first().click();
  if (heading !== undefined) await page.locator('[data-field-choice] input:not([type])').fill(heading);
  await page.getByRole('button', { name: 'Add column', exact: true }).click();
}

{
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.goto(`${base}?scene=columns-deployments`);
  await page.waitForSelector('text=ledger-api', { timeout: 30_000 });
  await shoot(page, '01-deployments-avant');

  await columns(page).click();
  await shoot(page, '02-menu-columns');

  await page.locator('[data-add-column]').click();
  await page.waitForSelector('[data-field-picker] [role=tree]');
  await shoot(page, '03-selecteur-ouvert');

  await page.getByRole('searchbox', { name: 'Search fields' }).fill('probe');
  await shoot(page, '04-arbre-recherche');

  await page.getByRole('searchbox', { name: 'Search fields' }).fill('pull');
  await page.locator('[data-field=".spec.template.spec.containers[*].imagePullPolicy"]').click();
  await shoot(page, '05-choix-rendu-value');

  await page.locator('[data-field-choice] label', { hasText: 'Per container' }).click();
  await shoot(page, '05b-choix-rendu-per-container');

  await page.getByRole('searchbox', { name: 'Search fields' }).fill('env');
  await page.locator('[data-field=".spec.template.spec.containers[*].env"]').click();
  await page.locator('[data-field-choice] input:not([type])').fill('Env');
  await shoot(page, '05c-choix-rendu-count-renomme');

  await page.getByRole('searchbox', { name: 'Search fields' }).fill('pull');
  await addField(page, 'pull', '.spec.template.spec.containers[*].imagePullPolicy', 'Value', 'Pull policy');
  await addField(page, 'env', '.spec.template.spec.containers[*].env', 'Count', 'Env');
  await addField(page, 'readiness', '.spec.template.spec.containers[*].readinessProbe', 'Present', 'Readiness');
  await page.getByRole('button', { name: 'Done', exact: true }).click();

  await columns(page).click();
  await page.getByRole('checkbox', { name: 'Image' }).click();
  await shoot(page, '06a-menu-apres-ajout');
  await page.keyboard.press('Escape');
  await shoot(page, '06-deployments-apres');

  await page.reload();
  await page.waitForSelector('text=ledger-api', { timeout: 30_000 });
  await shoot(page, '07-apres-rechargement');
  await context.close();
}

{
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.goto(`${base}?scene=columns-certificates`);
  await page.waitForSelector('text=storefront', { timeout: 30_000 });
  await columns(page).click();
  await page.locator('[data-add-column]').click();
  await page.waitForSelector('[data-printer-columns]');
  await shoot(page, '08-crd-printercolumns');
  await page.locator('[data-add-printer=".spec.issuerRef.name"]').click();
  await page.locator('[data-add-printer=\'.status.conditions[?(@.type=="Ready")].message\']').click();
  await page.getByRole('button', { name: 'Done', exact: true }).click();
  await shoot(page, '09-crd-apres');
  await context.close();
}

{
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, reducedMotion: 'reduce', hasTouch: true });
  const page = await context.newPage();
  await page.goto(`${base}?scene=columns-deployments`);
  await page.waitForSelector('text=ledger-api', { timeout: 30_000 });
  await columns(page).click();
  await shoot(page, '10-menu-390');
  await page.locator('[data-add-column]').click();
  await page.waitForSelector('[data-field-picker] [role=tree]');
  await page.getByRole('searchbox', { name: 'Search fields' }).fill('pull');
  await page.locator('[data-field=".spec.template.spec.containers[*].imagePullPolicy"]').click();
  await shoot(page, '11-selecteur-390');
  await context.close();
}

{
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.goto(`${base}?scene=columns-deployments-extra`);
  await page.waitForSelector('text=ledger-api', { timeout: 30_000 });
  await columns(page).click();
  await page.waitForSelector('[data-extra-columns]');
  await shoot(page, '12-menu-extra-1280');
  await page.locator('[data-extra-columns] [data-rename]').click();
  await page.locator('[data-extra-columns] [data-rename-field]').fill('Warnings');
  await shoot(page, '14a-extra-renommage-1280');
  await page.keyboard.press('Enter');
  await page.waitForSelector('[data-extra-columns] [data-rename-back]');
  await shoot(page, '14-extra-renomme-1280');
  await context.close();
}

{
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, reducedMotion: 'reduce', hasTouch: true });
  const page = await context.newPage();
  await page.goto(`${base}?scene=columns-deployments-extra`);
  await page.waitForSelector('text=ledger-api', { timeout: 30_000 });
  await columns(page).click();
  await page.waitForSelector('[data-extra-columns]');
  await shoot(page, '13-menu-extra-390');
  await context.close();
}

await browser.close();
