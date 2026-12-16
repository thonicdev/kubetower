import { expect, test } from '@playwright/test';
import { BULK_COUNT } from './pods.fixture';
import { px } from './layoutkit';

/* -------------------------------------------------------------------------- */
/* 26 - a selection's confirmation is over the dock                          */
/* -------------------------------------------------------------------------- */

/**
 * Thirty pods to delete with a pod's log open in the dock (#538), at its
 * default height and at its tallest. Two readings:
 *
 * - the confirm button is what a pointer finds at the button's own center;
 * - nothing around the dialog holds it: no ancestor with a `z-index`, and no
 *   scroller. A dialog inside the selection bar is at the bar's level and not
 *   its own, and inside the list's scroller. The engine this runs on paints
 *   that right all the same; on macOS it was reported under the log, so the
 *   first reading alone would not have caught it.
 */
for (const width of [390, 1440]) {
  for (const height of ['default', 'tallest'] as const) {
    test(`the confirmation of ${String(BULK_COUNT)} pods is over a log in the dock at its ${height} height, at ${String(width)}`, async ({ page }) => {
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
      if (height === 'tallest') await page.getByRole('separator', { name: 'Resize the panel' }).press('End');

      await page.locator('#bulk-bar').getByRole('button', { name: 'Delete' }).press('Enter');
      await page.getByRole('dialog', { name: `Delete ${String(BULK_COUNT)} objects?` }).waitFor();

      const found = await page.evaluate(() => {
        const commit = document.querySelector('[role="dialog"] [data-commit]');
        const veil = document.querySelector('[role="dialog"]')?.parentElement;
        const dock = document.getElementById('dock');
        if (commit === null || !(veil instanceof HTMLElement) || dock === null) throw new Error('no confirm button, veil or dock');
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
          dock: dock.getBoundingClientRect().top,
          holders,
        };
      });
      console.log(`confirm at ${String(width)}, ${height}: ends at ${px(found.bottom)}, the dock starts at ${px(found.dock)}`);
      // Otherwise the dock could not have covered it, and this reads nothing.
      expect(found.bottom, 'the confirm button is above the dock: the test measures nothing').toBeGreaterThan(found.dock);
      expect(found.onTop, `the pointer finds ${found.on} where the confirm button is`).toBe(true);
      expect(found.holders, 'the dialog is held by what is around it').toEqual([]);
    });
  }
}
