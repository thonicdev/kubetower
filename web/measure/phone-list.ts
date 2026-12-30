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
  /** Words of the table the list leaves out, on purpose. */
  without?: RegExp;
}

/** What each row says, word by word: a dash says there is nothing. A word is
 *  one element's own text, whole over the places where it may break. */
const words = (page: Page, at: string): Promise<string[][]> =>
  page.locator(at).evaluateAll((all) =>
    all.map((row) =>
      [row, ...row.querySelectorAll('*')]
        .filter((e) => e.checkVisibility())
        .flatMap((e) => [...e.childNodes].map((n) => (n.nodeType === Node.TEXT_NODE ? (n.textContent ?? '') : n.nodeName === 'WBR' ? '' : ' ')).join('').toLowerCase().split(/[\s·,]+/))
        .filter((w) => w !== '' && w !== '—'),
    ),
  );

/** The words of `row` that `list` does not have, or not as many times. */
function missing(row: readonly string[], list: readonly string[], without?: RegExp): string[] {
  const left = [...list];
  return row.filter((w) => {
    const at = left.indexOf(w);
    if (at >= 0) left.splice(at, 1);
    return at < 0 && without?.test(w) !== true;
  });
}

/** The boxes of the page that are read by scrolling sideways, by what they start with. */
const boxes = (page: Page, grid = '[data-no-grid]'): Promise<string[]> =>
  page.locator('main *').evaluateAll((all, apart) =>
    all.filter((e) => e.closest(apart) === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 60)),
    grid,
  );

/** On a phone the table is a list with every row of it, whole; on a desktop it is the table. */
export function phoneList({ scene, rows, press, grid, small, without }: PhoneListScene): void {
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
      const table = await words(page, `main table ${rows}`);
      const drawn = table.length;
      expect(drawn).toBeGreaterThan(0);
      await open(page, width);
      expect(await page.locator(`main [data-phone-list] ${rows}`).count()).toBe(drawn);
      expect(await page.locator(`main table ${rows}`).count()).toBe(0);
      const list = await words(page, `main [data-phone-list] ${rows}`);
      expect(table.map((row, i) => missing(row, list[i] ?? [], without)).filter((left) => left.length > 0)).toEqual([]);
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
  test(`at 390 with its text twice as large, ${scene} ${press ?? ''} keeps ${rows} inside the list`, async ({ page }) => {
    await open(page, 390);
    await page.evaluate(() => {
      document.documentElement.style.fontSize = '32px';
    });
    const past = await page.locator('main [data-phone-list]').evaluateAll((lists) =>
      lists.flatMap((list) => {
        const edge = list.getBoundingClientRect().right + 1;
        return [...list.querySelectorAll('*')].filter((e) => e.childElementCount === 0 && e.textContent !== '' && !e.classList.contains('sr-only') && e.getBoundingClientRect().right > edge).map((e) => e.textContent);
      }),
    );
    expect(past).toEqual([]);
  });
  test(`${scene} ${press ?? ''} on a phone that is turned keeps the focus on its row, and the row in sight`, async ({ page }) => {
    await open(page, 390);
    const at = `:is(tr, li)${rows}`;
    const held = page.locator(`main ${at}`).filter({ has: page.locator('a[href], button') }).last();
    if ((await held.count()) === 0) return;
    const [attribute, value] = await held.evaluate((e) => {
      const name = e.getAttributeNames().find((n) => n.startsWith('data-')) ?? '';
      e.scrollIntoView({ block: 'center' });
      e.querySelector<HTMLElement>('a[href], button')?.focus({ preventScroll: true });
      return [name, e.getAttribute(name) ?? ''] as const;
    });
    for (const [width, height, kind] of [[844, 390, 'tr'], [390, 844, 'li']] as const) {
      // The page notes the row being read once it has stood still.
      await page.waitForTimeout(300);
      await page.setViewportSize({ width, height });
      const row = page.locator(`main ${kind}${rows}`).and(page.locator(`[${attribute}=${JSON.stringify(value)}]`));
      await expect(row.first()).toBeInViewport();
      expect(await row.first().evaluate((e) => e.contains(document.activeElement))).toBe(true);
    }
  });
  test(`at 1280, ${scene} ${press ?? ''} is a table with ${rows}, inside its frame`, async ({ page }) => {
    await open(page, 1280);
    expect(await page.locator('main [data-phone-list]').count()).toBe(0);
    expect(await boxes(page, grid)).toEqual([]);
  });
}
