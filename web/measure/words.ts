import type { Page } from '@playwright/test';

/** Letters a word may have and still be asked to be on one line: a longer one may have to break on a phone. */
const SHORT = 12;

/** The words of the page's main area drawn on more than one line, as `wor|d`. A
 *  column squeezed to a few pixels goes past no edge and scrolls nothing: its
 *  words in pieces are what says that it cannot be read. `letters` is the
 *  longest word asked to be whole. */
export async function brokenWords(page: Page, letters = SHORT): Promise<string[]> {
  return page.evaluate((short) => {
    const main = document.querySelector('main') ?? document.body;
    const walk = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
    const broken: string[] = [];
    for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
      const text = node.nodeValue ?? '';
      const parent = node.parentElement;
      // What only a screen reader has is a pixel wide.
      if (parent === null || parent.closest('.sr-only, svg, pre, textarea') !== null || parent.getClientRects().length === 0) continue;
      for (const word of text.matchAll(/[\p{L}\p{N}]+/gu)) {
        if (word[0].length < 2 || word[0].length > short) continue;
        const tops = [...word[0]].map((_, i) => {
          const range = document.createRange();
          range.setStart(node, word.index + i);
          range.setEnd(node, word.index + i + 1);
          return range.getBoundingClientRect().top;
        });
        if (Math.max(...tops) - Math.min(...tops) < 4) continue;
        broken.push(`${[...word[0]].map((letter, i) => (i > 0 && (tops[i] ?? 0) - (tops[i - 1] ?? 0) >= 4 ? `|${letter}` : letter)).join('')} in "${text.trim().slice(0, 40)}"`);
      }
    }
    return broken;
  }, letters);
}

/** The texts of the page's main area that an edge cuts, its heads included: past
 *  the side of a box that hides what overflows, or past the page. Left out: a
 *  text that ends in an ellipsis, which says that it goes on, and a box that
 *  scrolls, which `sideways` and the checks of the tables read. */
export async function cutText(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const main = document.querySelector('main') ?? document.body;
    const walk = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
    const cut: string[] = [];
    for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
      const parent = node.parentElement;
      if ((node.nodeValue ?? '').trim() === '' || parent === null || parent.closest('.sr-only, svg, textarea') !== null || !parent.checkVisibility({ visibilityProperty: true })) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const rects = [...range.getClientRects()].filter((r) => r.width > 0);
      if (rects.length === 0) continue;
      const left = Math.min(...rects.map((r) => r.left));
      const right = Math.max(...rects.map((r) => r.right));
      for (let box: Element | null = parent; box !== null; box = box === main ? null : box.parentElement) {
        const { overflowX, textOverflow } = getComputedStyle(box);
        if (box !== main && overflowX === 'visible') continue;
        const edge = box.getBoundingClientRect();
        if (left >= edge.left - 1 && right <= edge.right + 1) continue;
        if (textOverflow !== 'ellipsis' && (box === main || !/auto|scroll/.test(overflowX))) cut.push((node.nodeValue ?? '').trim().slice(0, 60));
        break;
      }
    }
    return cut;
  });
}

/** The texts of the page's main area that an edge cuts, its heads included: past
 *  the side of a box that hides what overflows, or past the page. Left out: a
 *  text that ends in an ellipsis, which says that it goes on, and a box that
 *  scrolls, which `sideways` and the checks of the tables read. */
export async function cutText(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const main = document.querySelector('main') ?? document.body;
    const walk = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
    const cut: string[] = [];
    for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
      const parent = node.parentElement;
      if ((node.nodeValue ?? '').trim() === '' || parent === null || parent.closest('.sr-only, svg, textarea') !== null || !parent.checkVisibility({ visibilityProperty: true })) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const rects = [...range.getClientRects()].filter((r) => r.width > 0);
      if (rects.length === 0) continue;
      const left = Math.min(...rects.map((r) => r.left));
      const right = Math.max(...rects.map((r) => r.right));
      for (let box: Element | null = parent; box !== null; box = box === main ? null : box.parentElement) {
        const { overflowX, textOverflow } = getComputedStyle(box);
        if (box !== main && overflowX === 'visible') continue;
        const edge = box.getBoundingClientRect();
        if (left >= edge.left - 1 && right <= edge.right + 1) continue;
        if (textOverflow !== 'ellipsis' && (box === main || !/auto|scroll/.test(overflowX))) cut.push((node.nodeValue ?? '').trim().slice(0, 60));
        break;
      }
    }
    return cut;
  });
}
