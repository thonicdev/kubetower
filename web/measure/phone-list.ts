import { expect, test, type Locator, type Page } from '@playwright/test';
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
  /** A known fault: turned to its side the list is wholly in sight, and turned back its row is lost under the list before it. */
  lost?: boolean;
  /** What the table has and the list leaves out, on purpose. */
  apart?: string;
  /** The table says a value several times, which the list may say once. */
  repeats?: boolean;
  /** The rows have no control: there is no focus to give back. */
  inert?: boolean;
}

/** What each row says, word by word: a dash says there is nothing. A word is
 *  one element's own text, whole over the places where it may break; an image
 *  is its whole reference, wherever its line cuts it. */
const words = (page: Page, at: string, apart = '[data-none]'): Promise<string[][]> =>
  page.locator(at).evaluateAll((all, left) =>
    all.map((row) =>
      [row, ...row.querySelectorAll('*')]
        .filter((e) => e.checkVisibility() && e.closest(left) === null && e.parentElement?.closest('[data-image]') == null)
        .flatMap((e) => (e.getAttribute('data-image') ?? [...e.childNodes].map((n) => (n.nodeType === Node.TEXT_NODE ? (n.textContent ?? '') : n.nodeName === 'WBR' ? '' : ' ')).join('')).toLowerCase().split(/[\s·,]+/))
        .filter((w) => w !== '' && w !== '—'),
    ),
    apart,
  );

/** The words of `row` that `list` does not have, or not as many times. */
function missing(row: readonly string[], list: readonly string[], without?: RegExp, repeats = false): string[] {
  const left = [...list];
  return row.filter((w) => {
    const at = left.indexOf(w);
    if (at >= 0 && !repeats) left.splice(at, 1);
    return at < 0 && without?.test(w) !== true;
  });
}

/** The rows' own keys, which find a row again when the phone is turned. */
const keys = (page: Page, at: string): Promise<(string | null)[]> => page.locator(at).evaluateAll((all) => all.map((e) => e.getAttribute('data-row-key')));

/** The boxes of the page that are read by scrolling sideways, by what they start with. */
const boxes = (page: Page, grid = '[data-no-grid]'): Promise<string[]> =>
  page.locator('main *').evaluateAll((all, apart) =>
    all.filter((e) => e.closest(apart) === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 60)),
    grid,
  );

/** On a phone the table is a list with every row of it, whole; on a desktop it is the table. */
export function phoneList({ scene, rows, press, grid, small, without, apart, lost = false, repeats = false, inert = false }: PhoneListScene): void {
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
      const table = await words(page, `main table ${rows}`, apart);
      const drawn = table.length;
      const own = await keys(page, `main table ${rows}`);
      expect(own).not.toContain(null);
      expect(new Set(own).size).toBe(drawn);
      expect(drawn).toBeGreaterThan(0);
      await open(page, width);
      expect(await page.locator(`main [data-phone-list] ${rows}`).count()).toBe(drawn);
      expect(await page.locator(`main table ${rows}`).count()).toBe(0);
      expect(await keys(page, `main [data-phone-list] ${rows}`)).toEqual(own);
      const list = await words(page, `main [data-phone-list] ${rows}`);
      expect(table.map((row, i) => missing(row, list[i] ?? [], without, repeats)).filter((left) => left.length > 0)).toEqual([]);
      expect(await boxes(page, grid)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      // The heads of a grid are written upwards: a letter on each line.
      if (grid !== undefined) await page.addStyleTag({ content: `${grid} { display: none; }` });
      expect(await brokenWords(page)).toEqual([]);
      if (small === undefined) return;
      for (const control of (await page.locator(`main [data-phone-list] ${small}`).all()).slice(0, 12)) {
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
  /** Turns the phone and back: each time the row that `held` names is there, once and in sight. The page notes the row being read once it has stood still. */
  const turned = async (page: Page, focused: boolean, held: () => Promise<string>, then: (row: Locator) => Promise<void>): Promise<void> => {
    for (const [width, height, kind] of [[844, 390, 'tr'], [390, 844, 'li']] as const) {
      await page.waitForTimeout(300);
      const key = await held();
      await page.setViewportSize({ width, height });
      const row = page.locator(`main ${kind}${rows}[data-row-key=${JSON.stringify(key)}]`);
      await expect(row).toHaveCount(1);
      // Asked for, so that the list leaves `lost` the day its row is kept.
      if (lost && !focused && kind === 'li') await expect(row).not.toBeInViewport();
      else await expect(row).toBeInViewport();
      await then(row);
    }
  };
  test(`${scene} ${press ?? ''} ${rows} on a phone that is turned keeps the focus on its row, and the row in sight`, async ({ page }) => {
    await open(page, 390);
    const held = page.locator(`main li${rows}`).filter({ has: page.locator('a[href], button') });
    expect((await held.count()) === 0).toBe(inert);
    if (inert) return;
    const key = await held.last().evaluate((e) => {
      e.scrollIntoView({ block: 'center' });
      e.querySelector<HTMLElement>('a[href], button')?.focus({ preventScroll: true });
      return e.getAttribute('data-row-key') ?? '';
    });
    await turned(page, true, () => Promise.resolve(key), async (row) => {
      expect(await row.evaluate((e) => e.contains(document.activeElement))).toBe(true);
    });
  });
  test(`${scene} ${press ?? ''} ${rows} on a phone that is turned keeps the row being read in sight, with no focus`, async ({ page }) => {
    await open(page, 390);
    const row = page.locator(`main li${rows}`).last();
    const top = await row.evaluate((e) => {
      e.scrollIntoView({ block: 'center' });
      return e.closest('[data-phone-list]')?.getBoundingClientRect().top ?? 0;
    });
    test.skip(top >= 0, 'the whole list is in sight: nobody is in the middle of it');
    // The row at the middle of the window, each time: the last one may stand under it, and a row still in sight is not moved there.
    const middle = (): Promise<string> =>
      page.evaluate((at) => {
        const all = [...document.querySelectorAll(`main :is(li, tr)${at}`)];
        return (all.find((e) => e.getBoundingClientRect().bottom >= window.innerHeight / 2) ?? all.at(-1))?.getAttribute('data-row-key') ?? '';
      }, rows);
    await turned(page, false, middle, async () => {
      // A tab that was pressed may have it still.
      expect(await page.evaluate(() => document.activeElement?.closest('[data-row-key]') ?? null)).toBeNull();
    });
  });
  test(`at 1280, ${scene} ${press ?? ''} is a table with ${rows}, inside its frame`, async ({ page }) => {
    await open(page, 1280);
    expect(await page.locator('main [data-phone-list]').count()).toBe(0);
    expect(await boxes(page, grid)).toEqual([]);
  });
}
