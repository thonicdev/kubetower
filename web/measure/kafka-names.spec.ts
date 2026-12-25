import { expect, test } from '@playwright/test';

/* The names of Kafka Explorer's lists are read beside the console's own rail
 * and menu, whose room a window's width does not tell. Under 1000 px the menu
 * opens over the page; from there on it stands beside it. */
const LISTS = [
  { scene: 'groups', row: '#page [data-group]', count: 5 },
  { scene: 'topic-groups', row: '#page [data-group]', count: 3 },
  { scene: 'topics', row: '#page [data-topic]', count: 10 },
];

for (const width of [768, 800, 900, 1000, 1024, 1100, 1180, 1280]) {
  for (const menu of ['open', 'closed']) {
    for (const { scene, row, count } of LISTS) {
      test(`at ${String(width)}, menu ${menu}, ${scene} draws every name whole`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(`/?scene=console-extra-kafka-${scene}`);
        await expect(page.locator(row)).toHaveCount(count);
        const kinds = page.getByRole('navigation', { name: 'Resource kinds' });
        if ((await kinds.isVisible()) !== (menu === 'open')) await page.locator('button[aria-controls="menu"]').click();
        await expect(kinds).toBeVisible({ visible: menu === 'open' });
        const drawn = await page.locator(row).evaluateAll((rows) => {
          const edge = (rows[0]?.closest('ul') as Element).getBoundingClientRect().right;
          const cells = rows.flatMap((r) => [...r.querySelectorAll('*')]);
          const names = rows.map((r) => r.querySelector('[data-name]') as Element);
          return {
            cut: names.filter((n) => n.scrollWidth > n.clientWidth).map((n) => n.textContent),
            least: Math.min(...names.map((n) => n.getBoundingClientRect().width)),
            past: cells.filter((e) => e.getBoundingClientRect().right > edge + 0.5).map((e) => e.textContent),
          };
        });
        expect(drawn.cut).toEqual([]);
        expect(drawn.past).toEqual([]);
        // Room for a name longer than the example's: 160 px, some 22 letters.
        expect(drawn.least).toBeGreaterThanOrEqual(160);
      });
    }
  }
}
