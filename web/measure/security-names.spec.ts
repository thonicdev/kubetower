import { expect, test, type Page } from '@playwright/test';

/* The tables of Security Center on a computer: a long name goes to the next line
 * inside its table, and a name that fits its line keeps it. */
const TABLES = {
  cluster: ['[data-findings]'],
  rbac: ['[data-findings]'],
  policies: ['[data-policy-table]', '[data-resource-table]'],
  policy: ['[data-policy-results]'],
  workload: ['[data-containers]', '[data-cves]'],
  sbom: ['[data-containers]', '[data-sbom-images]', '[data-components]'],
} as const;
const FONTS = [
  ['its own font', ''],
  ['a wide font', ":root { --font-sans: 'DejaVu Sans', Verdana, sans-serif !important; --font-mono: 'DejaVu Sans Mono', monospace !important; }"],
] as const;

/** What a table scrolls by, the cells whose words are cut or leave them, and those on more than one line. */
const read = (page: Page, table: string) =>
  page.locator(`main table${table}`).evaluate((t) => {
    const box = t.parentElement!;
    // A digest is read by its first characters, and whole in its title.
    const cells = [...t.querySelectorAll('tbody td')].filter((c) => !c.textContent.startsWith('sha256:'));
    const words = (c: Element): DOMRect[] => {
      const range = document.createRange();
      range.selectNodeContents(c);
      return [...range.getClientRects()];
    };
    const out = (c: Element): boolean => c.scrollWidth > c.clientWidth || words(c).some((w) => w.right > c.getBoundingClientRect().right + 1);
    return {
      sideways: box.scrollWidth - box.clientWidth,
      out: cells.filter(out).map((c) => c.textContent),
      tall: Math.max(...[...t.querySelectorAll('tbody tr')].map((r) => r.getBoundingClientRect().height)),
      text: t.textContent,
    };
  });

for (const names of ['held', 'names', 'longest'] as const) {
  for (const [view, tables] of Object.entries(TABLES)) {
    test(`at 1280 the tables of ${view} keep ${names === 'held' ? 'a name that fits on its line' : `${names === 'names' ? 'long' : 'the longest'} names inside them`}`, async ({ page }) => {
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(`/?scene=console-extra-security-${names}-${view}&welcome=off`);
      for (const table of tables) await page.locator(`main table${table} tbody tr`).first().waitFor();
      for (const [font, style] of FONTS) {
        if (style !== '') await page.addStyleTag({ content: style });
        for (const table of tables) {
          const now = await read(page, table);
          expect(now.sideways, `${table} in ${font}`).toBe(0);
          expect(now.out, `${table} in ${font}`).toEqual([]);
          // One line of a compact row, and no second one. A kind, a namespace and a name in one cell are longer than a line, and the name of a policy wraps in a column of its own width.
          if (names === 'held' && ['[data-resource-table]', '[data-containers]', '[data-cves]', '[data-sbom-images]', '[data-components]'].includes(table)) expect(now.tall, `${table} in ${font}`).toBeLessThan(36);
        }
      }
    });
  }
}
