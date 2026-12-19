import { expect, test } from '@playwright/test';
import { BULK_COUNT } from './pods.fixture';
import { px } from './layoutkit';

/* -------------------------------------------------------------------------- */
/* 26 - a selection's confirmation is over the dock                          */
/* -------------------------------------------------------------------------- */

/**
 * Thirty pods to delete with a pod's log open in the dock (#538), at its
 * default height and at its tallest, and with the dock's scope menu open, whose
 * list and scrim carry a `z-index` of their own. Two readings:
 *
 * - the confirm button is what a pointer finds at the button's own center.
 *   A dialog inside the selection bar is at the bar's level and not its own,
 *   and the open scope menu covers it;
 * - nothing around the dialog holds it: no ancestor with a `z-index`, and no
 *   scroller. This one is for the log alone: the engine this runs on paints a
 *   dialog inside the bar over it all the same, and on macOS it was reported
 *   under it.
 */
for (const width of [390, 1440]) {
  for (const dock of ['at its default height', 'at its tallest height', 'with its scope menu open'] as const) {
    test(`the confirmation of ${String(BULK_COUNT)} pods is over a log in the dock ${dock}, at ${String(width)}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/?scene=console-pods-bulk');
      const row = page.locator('[data-rowid="observability/prometheus-0"]');
      await row.click({ button: 'right' });
      await page.getByRole('menuitem', { name: 'Logs', exact: true }).click();
      await page.getByText('/api/shipping/quote').first().waitFor();

      // From the keyboard: at 390 the bar floats over some of the boxes.
      const boxes = page.getByRole('checkbox', { name: /^Select [^ ]+\/[^ ]+$/ });
      for (let at = 0; at < BULK_COUNT; at += 1) await boxes.nth(at).press('Space');
      await expect(page.getByText(`${String(BULK_COUNT)} selected`)).toBeVisible();
      if (dock === 'at its tallest height') await page.getByRole('separator', { name: 'Resize the panel' }).press('End');
      if (dock === 'with its scope menu open') {
        await page.locator('#dock button[aria-haspopup="menu"]').first().press('Enter');
        await page.getByRole('menu', { name: 'Where the open panels are' }).waitFor();
      }

      await page.locator('#bulk-bar').getByRole('button', { name: 'Delete' }).press('Enter');
      await page.getByRole('dialog', { name: `Delete ${String(BULK_COUNT)} objects?` }).waitFor();
      // Still open under the dialog: otherwise the readings below are of a
      // closed menu.
      if (dock === 'with its scope menu open') {
        await expect(page.getByRole('menu', { name: 'Where the open panels are' })).toBeVisible();
      }

      const found = await page.evaluate(() => {
        const commit = document.querySelector('[role="dialog"] [data-commit]');
        const veil = document.querySelector('[role="dialog"]')?.parentElement;
        const panel = document.getElementById('dock');
        if (commit === null || !(veil instanceof HTMLElement) || panel === null) throw new Error('no confirm button, veil or dock');
        const box = commit.getBoundingClientRect();
        const on = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
        const holders: string[] = [];
        for (let one = veil.parentElement; one !== null && one !== document.body; one = one.parentElement) {
          const style = getComputedStyle(one);
          if (style.zIndex !== 'auto' || /auto|scroll/.test(`${style.overflowX} ${style.overflowY}`)) {
            holders.push(`${one.tagName.toLowerCase()}#${one.id}`);
          }
        }
        return {
          onTop: on !== null && commit.contains(on),
          on: on === null ? 'nothing' : `${on.tagName.toLowerCase()}.${on.className}`,
          bottom: box.bottom,
          dock: panel.getBoundingClientRect().top,
          holders,
        };
      });
      console.log(`confirm at ${String(width)}, dock ${dock}: ends at ${px(found.bottom)}, the dock starts at ${px(found.dock)}`);
      // Otherwise the dock could not have covered it, and this reads nothing.
      expect(found.bottom, 'the confirm button is above the dock: the test measures nothing').toBeGreaterThan(found.dock);
      expect(found.onTop, `the pointer finds ${found.on} where the confirm button is`).toBe(true);
      expect(found.holders, 'the dialog is held by what is around it').toEqual([]);
    });
  }
}
