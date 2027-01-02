import { expect, test, type Locator, type Page } from '@playwright/test';
import { LARGER, twiceAsLarge } from './larger';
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
  /** Words of the list that neither the row nor the heads of the table have, on purpose. */
  adds?: RegExp;
  /** What the table has and the list leaves out, on purpose. */
  apart?: string;
  /** The table says a value several times, which the list may say once. */
  repeats?: boolean;
  /** The rows have no control: there is no focus to give back. */
  inert?: boolean;
}

/** What each row says, word by word: a dash too, which says that nothing is known. A word is
 *  one element's own text, whole over the places where it may break; an image
 *  is its whole reference, wherever its line cuts it. `hidden` reads the columns
 *  the table has no room for, too. */
const words = (page: Page, at: string, apart = '[data-none]', hidden = false): Promise<string[][]> =>
  page.locator(at).evaluateAll((all, [left, unseen]) =>
    all.map((row) =>
      [row, ...row.querySelectorAll('*')]
        .filter((e) => (unseen || e.checkVisibility()) && e.closest(left) === null && e.parentElement?.closest('[data-image]') == null)
        .flatMap((e) => (e.getAttribute('data-image') ?? [...e.childNodes].map((n) => (n.nodeType === Node.TEXT_NODE ? (n.textContent ?? '') : n.nodeName === 'WBR' ? '' : ' ')).join('')).toLowerCase().split(/[\s·,]+/))
        .filter((w) => w !== ''),
    ),
    [apart, hidden] as const,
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

/** Where each row leads. */
const links = (page: Page, at: string): Promise<string[][]> => page.locator(at).evaluateAll((all) => all.map((row) => [...row.querySelectorAll('a[href]')].map((a) => a.getAttribute('href') ?? '')));

/** The figures of `at` drawn on more than one line, as they are read. */
export const brokenFigures = (page: Page, at: string): Promise<string[]> =>
  page.locator(at).evaluateAll((all) =>
    all.flatMap((row) => {
      const walk = document.createTreeWalker(row, NodeFilter.SHOW_TEXT);
      const broken: string[] = [];
      for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
        for (const figure of (node.nodeValue ?? '').matchAll(/(?<!\S)\d[\d,./]*[%x]?(?!\S)/g)) {
          const range = document.createRange();
          range.setStart(node, figure.index);
          range.setEnd(node, figure.index + figure[0].length);
          if (new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size > 1) broken.push(`${figure[0]} of ${row.getAttribute('data-row-key') ?? ''}`);
        }
      }
      return broken;
    }),
  );

/** The rows' own keys, which find a row again when the phone is turned. */
const keys = (page: Page, at: string): Promise<(string | null)[]> => page.locator(at).evaluateAll((all) => all.map((e) => e.getAttribute('data-row-key')));

/** The boxes of the page that are read by scrolling sideways, by what they start with. */
const boxes = (page: Page, grid = '[data-no-grid]'): Promise<string[]> =>
  page.locator('main *').evaluateAll((all, apart) =>
    all.filter((e) => e.closest(apart) === null && e.clientWidth > 0 && e.scrollWidth > e.clientWidth && /auto|scroll/.test(getComputedStyle(e).overflowX)).map((e) => (e.textContent ?? '').slice(0, 60)),
    grid,
  );

/** On a phone the table is a list with every row of it, whole; on a desktop it is the table. */
export function phoneList({ scene, rows, press, grid, small, without, adds, apart, repeats = false, inert = false }: PhoneListScene): void {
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
      const heads = (await words(page, `main table:has(${rows}) thead`, undefined, true)).flat();
      const to = await links(page, `main table ${rows}`);
      const known = await words(page, `main table ${rows}`, apart, true);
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
      // A value the table does not say: an unknown drawn as a zero is one.
      expect(list.map((row, i) => missing(row, [...(known[i] ?? []), ...heads], adds, repeats)).filter((left) => left.length > 0)).toEqual([]);
      expect(await links(page, `main [data-phone-list] ${rows}`)).toEqual(to);
      expect(await brokenFigures(page, `main [data-phone-list] ${rows}`)).toEqual([]);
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
  for (const larger of LARGER)
  test(`at 390 with ${larger} twice as large, ${scene} ${press ?? ''} keeps ${rows} inside the list`, async ({ page }) => {
    await open(page, 390);
    await twiceAsLarge(page, larger);
    const past = await page.locator('main [data-phone-list]').evaluateAll((lists) =>
      lists.flatMap((list) => {
        const edge = list.getBoundingClientRect().right + 1;
        return [...list.querySelectorAll('*')].filter((e) => e.childElementCount === 0 && e.textContent !== '' && !e.classList.contains('sr-only') && e.getBoundingClientRect().right > edge).map((e) => e.textContent);
      }),
    );
    expect(past).toEqual([]);
  });
  const UPRIGHT = [390, 844, 'li'] as const;
  const ASIDE = [844, 390, 'tr'] as const;
  type Way = typeof UPRIGHT | typeof ASIDE;
  /**
   * Turns the phone each way: each time the row that `held` names is there, once, and the row being read is in sight. That is
   * the one that `held` names, unless a row of another list is in sight at the middle of the window. At the top of the page nobody
   * has read past its head: it stays there, but for the row a turn has brought. The page notes the row once it has stood still.
   */
  const turned = async (page: Page, ways: readonly Way[], held: (was: string) => Promise<string>, then: (row: Locator) => Promise<void>): Promise<void> => {
    let key = '';
    let read: { key: string; other: boolean } | undefined;
    for (const [width, height, kind] of ways) {
      await page.waitForTimeout(300);
      key = await held(key);
      const now = await page.evaluate((at) => {
        const row = [...document.querySelectorAll('main :is(li, tr)[data-row-key]')].find((e) => e.getBoundingClientRect().bottom >= window.innerHeight / 2);
        return {
          focused: document.activeElement?.closest('[data-row-key]') != null,
          top: [...document.querySelectorAll('*')].every((e) => e.scrollTop === 0),
          other: row === undefined || row.matches(at) || row.getBoundingClientRect().top >= window.innerHeight ? '' : (row.getAttribute('data-row-key') ?? ''),
        };
      }, rows);
      if (now.focused || (!now.top && now.other === '')) read = { key, other: false };
      else if (!now.top) read = { key: now.other, other: true };
      await page.setViewportSize({ width, height });
      const row = page.locator(`main ${kind}${rows}[data-row-key=${JSON.stringify(key)}]`);
      await expect(row).toHaveCount(1);
      if (read === undefined) expect(await page.evaluate(() => [...document.querySelectorAll('*')].every((e) => e.scrollTop === 0))).toBe(true);
      else await expect(page.locator(`main ${kind}${read.other ? `:not(${rows})` : rows}[data-row-key=${JSON.stringify(read.key)}]`)).toBeInViewport();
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
    await turned(page, [ASIDE, UPRIGHT], () => Promise.resolve(key), async (row) => {
      expect(await row.evaluate((e) => e.contains(document.activeElement))).toBe(true);
    });
  });
  /** The row at the middle of the window, or the last one over it; at the top of the page, the one that the turn before kept. */
  const middle = (page: Page, was: string): Promise<string> =>
    page.evaluate(([at, kept]) => {
      if (kept !== '' && [...document.querySelectorAll('*')].every((e) => e.scrollTop === 0)) return kept;
      const all = [...document.querySelectorAll(`main :is(li, tr)${at}`)];
      return (all.find((e) => e.getBoundingClientRect().bottom >= window.innerHeight / 2) ?? all.at(-1))?.getAttribute('data-row-key') ?? '';
    }, [rows, was] as const);
  const unfocused = async (page: Page): Promise<void> => {
    // A tab that was pressed may have it still.
    expect(await page.evaluate(() => document.activeElement?.closest('[data-row-key]') ?? null)).toBeNull();
  };
  for (const [from, start, ways] of [
    ['upright, at its last row', UPRIGHT, [ASIDE, UPRIGHT]],
    ['on its side, at the head of the list', ASIDE, [UPRIGHT, ASIDE]],
  ] as const) {
    test(`${scene} ${press ?? ''} ${rows} on a phone turned from ${from}, keeps the row being read in sight, with no focus`, async ({ page }) => {
      await open(page, 390);
      const [width, height, kind] = start;
      await page.setViewportSize({ width, height });
      const all = page.locator(`main ${kind}${rows}`);
      if (start === UPRIGHT) await all.last().evaluate((e) => e.scrollIntoView({ block: 'center' }));
      else await all.first().evaluate((e) => (e.closest('table') ?? e).scrollIntoView({ block: 'start' }));
      await turned(page, ways, (was) => middle(page, was), () => unfocused(page));
    });
  }
  test(`at 1280, ${scene} ${press ?? ''} is a table with ${rows}, inside its frame`, async ({ page }) => {
    await open(page, 1280);
    expect(await page.locator('main [data-phone-list]').count()).toBe(0);
    expect(await boxes(page, grid)).toEqual([]);
  });
}
