import type { Locator } from '@playwright/test';

/** What is wrong with the room a finger has on each of these controls: an area
 *  under 44 px, what is past the drawing included, or one that takes a press
 *  meant for the control beside it. Each control must be on the screen. */
export async function touchFaults(controls: Locator): Promise<string[]> {
  return controls.evaluateAll((all) => {
    const faults: string[] = [];
    const ANY = 'button, a[href], input, select, summary, [role="button"], [role="tab"]';
    const LAYER = '[role="dialog"], [data-object-chrome="drawer"]';
    const on = (one: Element, x: number, y: number): boolean => {
      const hit = document.elementFromPoint(x, y);
      if (hit === null) return false;
      const label = hit.closest('label');
      return one.contains(hit) || (label !== null && label.control === one);
    };
    const name = (one: Element): string => one.getAttribute('aria-label') ?? (one.textContent.trim() || one.id);
    for (const one of all) {
      const box = one.getBoundingClientRect();
      const [x, y] = [box.left + box.width / 2, box.top + box.height / 2];
      // A pixel inside 44 on each side: what a point hits is settled on whole
      // pixels, and a box may start between two.
      const reach = 21;
      if (!on(one, x - reach, y) || !on(one, x + reach, y)) faults.push(`${name(one)}: under 44 px wide`);
      if (!on(one, x, y - reach) || !on(one, x, y + reach)) faults.push(`${name(one)}: under 44 px tall`);
      for (const other of document.querySelectorAll(ANY)) {
        const at = other.getBoundingClientRect();
        // A dialog, and an object's drawer on a phone, cover what is under them: that takes no press.
        if (other.closest(LAYER) !== one.closest(LAYER)) continue;
        if (other === one || at.width === 0 || at.left > box.right + 12 || at.right < box.left - 12 || at.top > box.bottom + 12 || at.bottom < box.top - 12) continue;
        for (const [px, py] of [[at.left + at.width / 2, at.top + 1], [at.left + at.width / 2, at.bottom - 1], [at.left + 1, at.top + at.height / 2], [at.right - 1, at.top + at.height / 2]] as const) {
          if (one.contains(document.elementFromPoint(px, py))) faults.push(`${name(one)}: over ${name(other)}`);
        }
      }
    }
    return [...new Set(faults)];
  });
}
