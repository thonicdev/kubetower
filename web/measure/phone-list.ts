import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';
import { brokenWords, cutText } from './words';

export interface PhoneListScene {
  scene: string;
  /** The table's rows and the list's, by the attribute both carry. */
  rows: string;
  /** What to press first, for a list behind a tab. */
  press?: string;
  /** A box that is a grid, and scrolls on a phone. */
  grid?: string;
  /** The small controls of a row, whose press reaches 44 px. */
  small?: string;
}

/** The boxes of the page that are read by scrolling sideways, by what they start with. */
const boxes = (page: Page, grid = '[data-no-grid]'): Promise<string[]> =>
  page.locator('main *').evaluateAll((all, apart) =>
    all.filter((e) => e.closest(apart) === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 60)),
    grid,
  );

/** On a phone the table is a list with every row of it, whole; on a desktop it is the table. */
export function phoneList({ scene, rows, press, grid, small }: PhoneListScene): void {
  const open = async (page: Page, width: number): Promise<void> => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(`/?scene=console-${scene}&welcome=off`);
    if (press !== undefined) await page.locator(press).first().click();
    await page.locator(`main ${rows}`).first().waitFor();
    await page.waitForLoadState('networkidle');
  };
  for (const width of [320, 390]) {
    test(`at ${String(width)}, ${scene} ${press ?? ''} lists ${rows} with nothing cut or scrolled sideways`, async ({ page }) => {
      await open(page, 1280);
      const drawn = await page.locator(`main table ${rows}`).count();
      expect(drawn).toBeGreaterThan(0);
      await open(page, width);
      expect(await page.locator(`main [data-phone-list] ${rows}`).count()).toBe(drawn);
      expect(await page.locator(`main table ${rows}`).count()).toBe(0);
      expect(await boxes(page, grid)).toEqual([]);
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      if (small === undefined) return;
      for (const nth of [0, 1, 2]) {
        const control = page.locator(`main [data-phone-list] ${small}`).nth(nth);
        await control.evaluate((e) => e.scrollIntoView({ block: 'center' }));
        expect(await touchFaults(control)).toEqual([]);
      }
    });
  }
  test(`at 1280, ${scene} ${press ?? ''} is a table with ${rows}, inside its frame`, async ({ page }) => {
    await open(page, 1280);
    expect(await page.locator('main [data-phone-list]').count()).toBe(0);
    expect(await boxes(page, grid)).toEqual([]);
  });
}
