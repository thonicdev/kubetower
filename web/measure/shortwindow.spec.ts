import { expect, test, type Page } from '@playwright/test';
import { show } from './layoutkit';

/**
 * Edit dialogs on a short window (#441): a 13-inch laptop's browser, a phone,
 * and one far shorter than the dialog. The box stays inside the window, and its
 * title and buttons stay in view without scrolling; what does not fit scrolls
 * inside the body, under the buttons.
 */

const SHORT = [
  { width: 1280, height: 560 },
  { width: 390, height: 664 },
];

async function inView(page: Page, where: string, names: readonly string[]): Promise<void> {
  const reading = await page.evaluate((wanted) => {
    const box = document.querySelector('[role="dialog"]');
    if (!(box instanceof HTMLElement)) throw new Error('no dialog');
    const r = box.getBoundingClientRect();
    const heading = box.querySelector('h2')?.getBoundingClientRect();
    const buttons = wanted.map((name) => {
      const button = [...box.querySelectorAll('button')].find((b) => b.textContent.trim() === name);
      const at = button?.getBoundingClientRect();
      return { name, top: at?.top ?? -1, bottom: at?.bottom ?? Infinity };
    });
    return { top: r.top, bottom: r.bottom, headingTop: heading?.top ?? -1, buttons, height: innerHeight };
  }, names);
  expect(reading.top, `${where}: the dialog starts above the window`).toBeGreaterThanOrEqual(0);
  expect(reading.bottom, `${where}: the dialog ends below the window`).toBeLessThanOrEqual(reading.height + 0.5);
  expect(reading.headingTop, `${where}: the title is out of view`).toBeGreaterThanOrEqual(0);
  for (const button of reading.buttons) {
    expect(button.top, `${where}: ${button.name} is above the window`).toBeGreaterThanOrEqual(0);
    expect(button.bottom, `${where}: ${button.name} is below the window`).toBeLessThanOrEqual(reading.height + 0.5);
  }
}

for (const viewport of SHORT) {
  const where = `${String(viewport.width)}x${String(viewport.height)}`;

  test(`Add column keeps its title and buttons in view at ${where}`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await show(page, 'columns-deployments');
    await page.waitForSelector('text=ledger-api');
    await page.getByRole('button', { name: 'Columns', exact: true }).click();
    await page.locator('[data-add-column]').click();
    await page.waitForSelector('[data-field-picker] [role=tree]');
    await page.getByRole('searchbox', { name: 'Search fields' }).fill('pull');
    await page.locator('[data-field=".spec.template.spec.containers[*].imagePullPolicy"]').click();
    await page.getByRole('searchbox', { name: 'Search fields' }).fill('');
    await page.waitForSelector('[data-field-choice] [data-render]');
    await inView(page, `${where}, Add column`, ['Done', 'Add column']);
  });

  test(`every extra's Edit keeps its title and buttons in view at ${where}`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await show(page, 'settings-extra');
    await page.waitForSelector('[data-extras] [data-extra]');
    const keys = await page.$$eval('[data-extra]', (all) =>
      all.filter((one) => one.querySelector('[data-extra-edit]') !== null).map((one) => one.getAttribute('data-extra') ?? ''),
    );
    expect(keys.length, 'no extra to edit').toBeGreaterThan(0);
    for (const key of keys) {
      await page.click(`[data-extra="${key}"] [data-extra-edit]`);
      await page.waitForSelector('[role="dialog"]');
      await inView(page, `${where}, ${key}`, ['Cancel', 'Save']);
      await page.keyboard.press('Escape');
      await page.waitForSelector('[role="dialog"]', { state: 'detached' });
    }
  });
}

// Far shorter than either dialog, so the body scrolls and only the sticky foot
// keeps the buttons in view.
test('Add column keeps its buttons in view at 1280x300', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 300 });
  await show(page, 'columns-deployments');
  await page.waitForSelector('text=ledger-api');
  await page.getByRole('button', { name: 'Columns', exact: true }).click();
  await page.locator('[data-add-column]').click();
  await page.waitForSelector('[data-field-picker] [role=tree]');
  await inView(page, '1280x300, Add column', ['Done', 'Add column']);
});

test('Create keeps its buttons in view at 1280x180', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 180 });
  await show(page, 'console-pods-create');
  await page.getByRole('button', { name: 'Create a Pod' }).click();
  await page.waitForSelector('[role="dialog"]');
  await inView(page, '1280x180, Create', ['Cancel', 'Continue']);
});

// Several releases on a short window: the versions scroll between the title and
// the foot, with a fade while more is below.
for (const viewport of [{ width: 1280, height: 300 }, { width: 390, height: 400 }]) {
  const where = `${String(viewport.width)}x${String(viewport.height)}`;
  test(`What's new keeps Close in view and shows more below at ${where}`, async ({ page }) => {
    await page.setViewportSize(viewport);
    // The console draws no What's new under automation; the scene asks for it as a person would see it.
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
    await page.goto('/?scene=console-whats-new-news');
    await page.waitForSelector('[data-whats-new="news"]');
    await inView(page, `${where}, What's new`, ['Close']);
    await expect(page.locator('[data-whats-new-more]'), `${where}: no fade while more is below`).toHaveCount(1);
    await page.locator('[data-dialog-body]').evaluate((body) => {
      body.scrollTop = body.scrollHeight;
    });
    await expect(page.locator('[data-whats-new-more]'), `${where}: a fade at the end`).toHaveCount(0);
    await inView(page, `${where}, What's new at the end`, ['Close']);
  });
}
