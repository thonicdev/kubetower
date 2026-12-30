import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';
import { LONG_WORD, cutText } from './words';

/** What a page says in a line of its own (`said.fixture.ts`), and how it is brought on the screen:
 *  a long word goes to the next line, and the page never scrolls sideways. */
const SAID: readonly { where: string; line: string; says: string; from?: number; act?: (page: Page) => Promise<void> }[] = [
  { where: 'empty', line: '[data-empty="server"] p', says: 'does not exist' },
  { where: 'filtered', line: '[data-empty="filtered"] p', says: 'matched' },
  { where: 'narrowed', line: '[data-empty="narrowed"] p', says: 'you may list' },
  { where: 'narrowed', line: '[data-note="access"]', says: 'are read' },
  { where: 'namespaced', line: '[data-empty="namespaced"] p', says: 'in namespace' },
  { where: 'kind', line: '[data-empty="kind"] p', says: 'on this cluster' },
  { where: 'remedy', line: '[data-remedy] p', says: 'Ask for:' },
  { where: 'ports', line: 'li span', says: 'Only TCP is forwarded' },
  {
    where: 'ports',
    line: 'li [role="alert"]',
    says: 'Nothing listens on',
    act: (page) => page.getByRole('button', { name: 'Forward', exact: true }).first().click(),
  },
  { where: 'check', line: '[data-cluster-down] [role="status"]', says: 'The check could not be made', act: (page) => page.locator('[data-cluster-down] button').first().click() },
  { where: 'connect', line: '[data-connect-failed]', says: 'Connect failed', act: (page) => page.getByRole('button', { name: 'Connect', exact: true }).click() },
  { where: 'release', line: '[data-fact="status"] td > span', says: 'is the deployed one' },
  { where: 'release', line: '[data-fact="description"] td', says: 'Upgrade failed' },
  // On a phone the list gives a row a height of its own, which cuts this line whatever its words are.
  { where: 'helm', line: 'td span', says: 'is the deployed one', from: 1280 },
  { where: 'helm', line: 'td span', says: 'The stored payload', from: 1280 },
];

for (const width of [320, 390, 1280]) {
  for (const long of [false, true]) {
    for (const { where, line, says, act } of SAID.filter(({ from = 0 }) => width >= from)) {
      test(`at ${String(width)}, ${where} says "${says}" in its frame${long ? ', a word of 100 letters in it' : ''}`, async ({ page }) => {
        await page.setViewportSize({ width, height: 844 });
        await page.goto(`/?scene=console-said-${where}${long ? '-long' : ''}&welcome=off`);
        await act?.(page);
        // With its own word: a line may be there before the word it is to say.
        const said = page.locator('main').locator(line).filter({ hasText: says }).filter({ hasText: long ? LONG_WORD.slice(0, 20) : /orders|pods/i }).last();
        await expect(said).toBeVisible();
        // The words themselves, not the box they are in: a word too long leaves its box as it was.
        const past = await said.evaluate((e) => {
          // A cell grows with its words: the frame of its table does not.
          const frames = [e.closest('td, li, section, [data-remedy], [data-empty]') ?? e, e.closest('.table-scroll') ?? e];
          const edge = Math.min(...frames.map((frame) => frame.getBoundingClientRect().right));
          const words = document.createRange();
          words.selectNodeContents(e);
          return Math.max(0, ...[...words.getClientRects()].map((r) => Math.round(r.right - edge)));
        });
        expect(past).toBe(0);
        // The room kept for the mark of a filter being read is never seen.
        expect((await cutText(page)).filter((text) => text !== 'filtering…')).toEqual([]);
        expect(await sideways(page)).toBe(0);
      });
    }
  }
}
