import type { Locator } from '@playwright/test';

/** What is wrong with the room a finger has on each of these controls: an area
 *  under 44 px, what is past the drawing included, or one that takes a press
 *  meant for the control beside it. A control that is off the screen, or under
 *  something else, is said to be so: its room cannot be read there. */
export async function touchFaults(controls: Locator): Promise<string[]> {
  if ((await controls.count()) === 0) throw new Error(`no control to press: ${String(controls)}`);
  return controls.evaluateAll((all) => {
    const faults: string[] = [];
    const ANY = 'button, a[href], input, select, summary, [role="button"], [role="tab"]';
    // Under 640 px an object's drawer lies over the list; wider, it stands beside it.
    const LAYER = `[role="dialog"]${window.innerWidth < 640 ? ', [data-object-chrome="drawer"]' : ''}`;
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
      // pixels, and a box may start between two. So 43 px pass, and 42 do not.
      const reach = 21;
      if (x - reach < 0 || y - reach < 0 || x + reach >= window.innerWidth || y + reach >= window.innerHeight) {
        faults.push(`${name(one)}: off the screen`);
        continue;
      }
      if (!on(one, x, y)) {
        faults.push(`${name(one)}: under something else`);
        continue;
      }
      if (!on(one, x - reach, y) || !on(one, x + reach, y)) faults.push(`${name(one)}: under 44 px wide`);
      if (!on(one, x, y - reach) || !on(one, x, y + reach)) faults.push(`${name(one)}: under 44 px tall`);
      for (const other of document.querySelectorAll(ANY)) {
        const at = other.getBoundingClientRect();
        // What lies under a dialog, or under that drawer, takes no press.
        if (other.closest(LAYER) !== one.closest(LAYER)) continue;
        if (other === one || at.width === 0 || at.left > box.right + 12 || at.right < box.left - 12 || at.top > box.bottom + 12 || at.bottom < box.top - 12) continue;
        // All along its edges, so that a corner or an end of a wide one counts;
        // 3 px inside, where a round corner is still its own. Its sides are read
        // 2 px in: two buttons joined as one share a border of 1.
        const across = Array.from({ length: Math.ceil(at.width / 8) + 1 }, (_, n) => Math.min(at.left + 3 + n * 8, at.right - 3));
        const down = Array.from({ length: Math.ceil(at.height / 8) + 1 }, (_, n) => Math.min(at.top + 3 + n * 8, at.bottom - 3));
        const edge = [...across.flatMap((px) => [[px, at.top + 1], [px, at.bottom - 1]] as const), ...down.flatMap((py) => [[at.left + 2, py], [at.right - 2, py]] as const)];
        if (edge.some(([px, py]) => one.contains(document.elementFromPoint(px, py)))) faults.push(`${name(one)}: over ${name(other)}`);
      }
    }
    return [...new Set(faults)];
  });
}
