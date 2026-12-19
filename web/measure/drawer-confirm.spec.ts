import { expect, test } from '@playwright/test';
import { px, show } from './layoutkit';

/* -------------------------------------------------------------------------- */
/* A confirmation opened in the drawer is over the whole page, at 390         */
/* -------------------------------------------------------------------------- */

/**
 * Below 640px the drawer is a sheet at `z-20`, and the menu's column, opened
 * over the page, is `z-30` (#637). A dialog drawn inside the sheet would be
 * held at the sheet's level, whatever its own `z-40` says. Two readings, with
 * the column closed and open:
 *
 * - nothing around the dialog holds it: no ancestor with a `z-index`;
 * - the confirm button is what a pointer finds at its own center.
 */
for (const column of ['closed', 'open over the page'] as const) {
  test(`a pod's Delete confirmation from the drawer is over the page at 390, the menu's column ${column}`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await show(page, 'console-drawer-pods-delete');
    await page.locator('#drawer:not([hidden]) [role="tab"]').first().waitFor();
    const remove = page.locator('#drawer').getByRole('button', { name: 'Delete', exact: true });
    await remove.waitFor();

    if (column === 'open over the page') {
      await page.keyboard.press('Control+b');
      await page.locator('[data-menu-backdrop]').waitFor();
    }
    // From the keyboard: the column's backdrop takes a pointer's press.
    await remove.press('Enter');
    const dialog = page.getByRole('dialog', { name: /^Delete/ });
    await dialog.waitFor();
    if (column === 'open over the page') {
      await expect(page.locator('[data-menu-backdrop]'), 'the column closed: the test measures nothing').toHaveCount(1);
    }

    const found = await page.evaluate(() => {
      const box = document.querySelector('[role="dialog"]');
      const commit = box?.querySelector('[data-commit]');
      const veil = box?.parentElement;
      if (commit === null || commit === undefined || !(veil instanceof HTMLElement)) throw new Error('no confirm button or veil');
      const at = commit.getBoundingClientRect();
      const on = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2);
      const holders: string[] = [];
      for (let one = veil.parentElement; one !== null && one !== document.documentElement; one = one.parentElement) {
        if (getComputedStyle(one).zIndex !== 'auto') holders.push(`${one.tagName.toLowerCase()}#${one.id}`);
      }
      const nav = document.querySelector('nav');
      const navBox = nav?.getBoundingClientRect();
      return {
        onTop: on !== null && commit.contains(on),
        on: on === null ? 'nothing' : `${on.tagName.toLowerCase()}.${on.className}`,
        center: at.left + at.width / 2,
        columnRight: navBox === undefined ? 0 : navBox.right,
        holders,
      };
    });
    console.log(`390, column ${column}: confirm centred at ${px(found.center)}, the column ends at ${px(found.columnRight)}`);
    expect(found.holders, 'the dialog is held by what is around it').toEqual([]);
    expect(found.onTop, `the pointer finds ${found.on} where the confirm button is`).toBe(true);
  });
}
