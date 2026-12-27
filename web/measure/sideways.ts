import type { Page } from '@playwright/test';

/** How far the page can be moved sideways, in pixels; 0 when it cannot. In the
 *  console the main area scrolls and the document never does, so a check of the
 *  document alone reads 0 on a page too wide for the screen: this reads both. */
export async function sideways(page: Page): Promise<number> {
  return page.evaluate(() => {
    const root = document.scrollingElement;
    if (root === null) throw new Error('no page');
    const main = document.querySelector('main');
    return Math.max(...[root, ...(main === null ? [] : [main])].map((area) => area.scrollWidth - area.clientWidth));
  });
}
