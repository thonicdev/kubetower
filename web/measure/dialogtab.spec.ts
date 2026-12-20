import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Tab stays in a dialog when its focus falls out, and skips hidden controls  */
/* -------------------------------------------------------------------------- */

/** The console's own Dialog: a tile's Customize icon window. */
async function openDialog(page: Page): Promise<void> {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=names&at=%2F');
  const tile = page.locator('#rail a[data-cluster]').first();
  await tile.waitFor();
  await tile.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Change color and icon' }).click();
  await page.locator('[data-editor]').getByRole('button', { name: 'Customize icon…' }).click();
  await page.getByRole('dialog', { name: /^Icon for / }).waitFor();
}

/** Where the focus is: inside the dialog or not, and on what. */
function where(page: Page): Promise<{ inside: boolean; at: string }> {
  return page.evaluate(() => {
    const box = document.querySelector('[role="dialog"][aria-modal="true"]');
    const at = document.activeElement;
    return {
      inside: box !== null && at !== null && box.contains(at),
      at: at === null ? 'nothing' : `${at.tagName} ${at.getAttribute('aria-label') ?? at.textContent ?? ''}`.trim().slice(0, 40),
    };
  });
}

test('a confirm that disables itself while its request runs keeps Tab in the dialog', async ({ page }) => {
  await openDialog(page);
  // A confirm as `disabled={isPending}` draws it: focused, then disabled.
  await page.evaluate(() => {
    const box = document.querySelector('[role="dialog"][aria-modal="true"]');
    const confirm = document.createElement('button');
    confirm.type = 'button';
    confirm.textContent = 'Confirm';
    confirm.dataset['test'] = 'confirm';
    box?.append(confirm);
    confirm.focus();
    confirm.disabled = true;
  });
  for (const key of ['Tab', 'Shift+Tab', 'Tab']) {
    await page.keyboard.press(key);
    const now = await where(page);
    expect(now.inside, `${key} after the confirm disabled itself left the dialog for ${now.at}`).toBe(true);
    await page.evaluate(() => {
      const confirm = document.querySelector<HTMLButtonElement>('[data-test="confirm"]');
      if (confirm === null) return;
      confirm.disabled = false;
      confirm.focus();
      confirm.disabled = true;
    });
  }
});

test('a dialog whose last controls are hidden wraps from the last drawn one', async ({ page }) => {
  await openDialog(page);
  const last = await page.evaluate(() => {
    const box = document.querySelector('[role="dialog"][aria-modal="true"]');
    if (box === null) return '';
    const drawn = document.createElement('button');
    drawn.type = 'button';
    drawn.textContent = 'Last drawn';
    const hidden = document.createElement('button');
    hidden.hidden = true;
    hidden.textContent = 'Hidden';
    const none = document.createElement('button');
    none.style.display = 'none';
    none.textContent = 'Not displayed';
    box.append(drawn, hidden, none);
    drawn.focus();
    return document.activeElement?.textContent ?? '';
  });
  expect(last).toBe('Last drawn');
  await page.keyboard.press('Tab');
  const now = await where(page);
  expect(now.inside, `Tab from the last drawn control left the dialog for ${now.at}`).toBe(true);
  expect(now.at).not.toContain('Last drawn');
  await page.keyboard.press('Shift+Tab');
  expect((await where(page)).at, 'Shift+Tab from the first control did not wrap to the last drawn one').toContain('Last drawn');
});
