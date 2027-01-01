import type { Page } from '@playwright/test';

/** What a person makes larger: the browser's own size, which scales the room
 *  too, or the letters alone, whose sizes are in pixels. */
export const LARGER = ['every size', 'the letters'] as const;
export type Larger = (typeof LARGER)[number];

const LETTERS = ['--text-2xs', '--text-xs', '--text-sm', '--text-base', '--text-lg', '--text-xl', '--text-2xl'];

/** Draws the page with `what` twice as large. */
export async function twiceAsLarge(page: Page, what: Larger): Promise<void> {
  await page.evaluate(
    ([all, letters]) => {
      const root = document.documentElement;
      const double = (e: HTMLElement, name: string): void => {
        const size = parseFloat(getComputedStyle(e).getPropertyValue(name));
        if (!(size > 0)) throw new Error(`no size for ${name}`);
        e.style.setProperty(name, `${String(2 * size)}px`);
      };
      if (all) double(root, 'font-size');
      else {
        for (const name of letters) double(root, name);
        // The words that no class sizes.
        double(document.body, 'font-size');
      }
    },
    [what === 'every size', LETTERS] as const,
  );
}
