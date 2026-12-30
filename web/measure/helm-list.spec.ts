import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { cutText } from './words';

/** The line under a release's status says that something still runs: on a phone too it is whole, and lies over nothing. */
for (const width of [320, 390, 1280]) {
  test(`at ${String(width)}, a release says its status and the line under it whole`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-helm-list&welcome=off');
    const rows = page.locator('#panel tbody tr[data-rowid]');
    await expect(rows).toHaveCount(4);
    for (const [name, status, line] of [
      ['shop/storefront', 'failed', 'Revision 40 is the deployed one'],
      ['payments/ledger', 'could not be read', 'The stored payload of revision 7 could not be read.'],
    ] as const) {
      const row = page.locator(`#panel tbody tr[data-rowid="${name}"]`);
      const read = await row.evaluate((tr, words) => {
        const texts: { text: string; box: DOMRect }[] = [];
        const walk = document.createTreeWalker(tr, NodeFilter.SHOW_TEXT);
        while (walk.nextNode()) {
          const range = document.createRange();
          range.selectNodeContents(walk.currentNode);
          const box = range.getBoundingClientRect();
          // What the values' two lines have no room for is not seen.
          const rest = walk.currentNode.parentElement?.closest('[data-phone-rest]')?.getBoundingClientRect();
          if (rest !== undefined && box.top >= rest.bottom - 1) continue;
          if (box.width > 0) texts.push({ text: walk.currentNode.textContent ?? '', box });
        }
        const edge = tr.getBoundingClientRect();
        return words.map((word) => {
          const own = texts.filter((one) => one.text === word);
          const box = own[0]?.box;
          if (own.length !== 1 || box === undefined) return `${word}: drawn ${String(own.length)} times`;
          const pill = tr.querySelector('[data-phone-line] [data-pill]')?.getBoundingClientRect();
          const out = box.top < edge.top || box.bottom > edge.bottom || box.right > edge.right;
          const over = texts.filter((one) => one.text !== word && one.box.left < box.right && one.box.right > box.left && one.box.top < box.bottom - 1 && one.box.bottom > box.top + 1);
          const pressed = pill !== undefined && texts.some((one) => one.box.bottom > pill.top + 1 && one.box.top < pill.top - 1);
          return out ? `${word}: past its row` : over.length > 0 ? `${word}: over ${over.map((one) => one.text).join()}` : pressed ? `${word}: its pill touches the line above` : 'whole';
        });
      }, [status, line]);
      expect(read, name).toEqual(['whole', 'whole']);
    }
    expect(await cutText(page)).toEqual([]);
    expect(await sideways(page)).toBe(0);
    // A release that is well is a row as tall as any list's.
    const well = await page.locator('#panel tbody tr[data-rowid="shop/catalog"]').evaluate((tr) => [tr.getBoundingClientRect().height, tr.querySelectorAll('[data-phone-line]').length]);
    if (width < 640) expect(well).toEqual([87, 0]);
  });
}
