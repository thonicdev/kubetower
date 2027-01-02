import type { Page } from '@playwright/test';

/** What can be twice as large: the spacing, in `rem`, which follows the size of
 *  the root, or the letters, whose sizes are in pixels and do not follow it. */
export const LARGER = ['the spacing', 'the letters'] as const;
export type Larger = (typeof LARGER)[number];

const LETTERS = ['--text-2xs', '--text-xs', '--text-sm', '--text-base', '--text-lg', '--text-xl', '--text-2xl'];

/** Draws the page with `what` twice as large. */
export async function twiceAsLarge(page: Page, what: Larger): Promise<void> {
  await page.evaluate(
    ([spacing, letters]) => {
      const root = document.documentElement;
      const double = (e: HTMLElement, name: string): void => {
        const size = parseFloat(getComputedStyle(e).getPropertyValue(name));
        if (!(size > 0)) throw new Error(`no size for ${name}`);
        e.style.setProperty(name, `${String(2 * size)}px`);
      };
      if (spacing) double(root, 'font-size');
      else {
        for (const name of letters) double(root, name);
        // The words that no class sizes.
        double(document.body, 'font-size');
      }
    },
    [what === 'the spacing', LETTERS] as const,
  );
}
