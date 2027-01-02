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

test('at 1280 a container and an image that each fit a line share the table', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-security-paired-workload&welcome=off');
  await page.locator('main table[data-containers] tbody tr').first().waitFor();
  for (const [font, style] of FONTS) {
    if (style !== '') await page.addStyleTag({ content: style });
    const now = await read(page, '[data-containers]');
    expect(now.sideways, font).toBe(0);
    expect(now.out, font).toEqual([]);
  }
});

/* Between a phone and 1280 px, the image of a container has the column one line of it asks for, up to the most the cell may take. */
for (const width of [640, 700, 767, 820, 1024, 1152, 1240]) {
  test(`at ${String(width)} the image of a container keeps its column`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-security-workload&welcome=off');
    await page.locator('main table[data-containers] tbody tr').first().waitFor();
    for (const [font, style] of FONTS) {
      if (style !== '') await page.addStyleTag({ content: style });
      const images = await page.locator('main [data-containers] td:nth-child(2)').evaluateAll((cells) =>
        cells.map((c) => {
          const narrow = window.innerWidth < 768;
          const line = document.createElement('span');
          line.textContent = c.textContent;
          line.style.cssText = 'position: absolute; white-space: nowrap';
          c.append(line);
          const one = line.getBoundingClientRect().width + 16;
          line.remove();
          // The most the cell may take: 24rem, and from 768 px what the other columns leave of the table's frame.
          const most = narrow ? 384 : Math.min(384, c.closest('table')!.parentElement!.clientWidth - 543);
          return { text: c.textContent, short: Math.max(0, Math.round(Math.min(one, most) - c.getBoundingClientRect().width)) };
        }),
      );
      expect(images.length).toBeGreaterThan(0);
      expect(images.filter((i) => i.short > 1), font).toEqual([]);
      const now = await read(page, '[data-containers]');
      // Under 768 px the frame scrolls, as the set widths alone are wider than it.
      if (width >= 768) expect(now.sideways, font).toBe(0);
      expect(now.out, font).toEqual([]);
    }
  });
}

test('at 1024 the line under a long name is no wider than its column was', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 900 });
  await page.goto('/?scene=console-extra-security-longest-cluster&welcome=off');
  const under = page.locator('main [data-findings] [data-under]:visible');
  await under.first().waitFor();
  const wide = await under.evaluateAll((all) => all.map((e) => e.getBoundingClientRect().width));
  expect(Math.max(...wide)).toBeLessThanOrEqual(272);
});
