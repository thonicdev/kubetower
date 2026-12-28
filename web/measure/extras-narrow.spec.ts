import { expect, test } from '@playwright/test';
import { brokenWords, cutText } from './words';

/* Labels and dates of two extras in the whole console, whose rail and menu
 * take room a window's width does not tell. */
for (const width of [320, 390, 768, 1024, 1280]) {
  test(`at ${String(width)}, no two labels of Cert Manager's strip overlap`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-certmanager');
    await expect(page.locator('[data-marks]')).toBeVisible();
    const boxes = await page.locator('[data-marks] > span').evaluateAll((all) =>
      all.map((e) => ({ label: e.textContent, box: e.getBoundingClientRect() })).filter((m) => m.box.width > 0).map((m) => ({ label: m.label, left: m.box.left, right: m.box.right })),
    );
    expect(boxes.map((b) => b.label)).toEqual(expect.arrayContaining(['Today', '+30 d', '+60 d', '+90 d']));
    const card = await page.getByRole('region', { name: 'At a glance' }).boundingBox();
    expect(Math.max(...boxes.map((b) => b.right))).toBeLessThanOrEqual((card?.x ?? 0) + (card?.width ?? 0));
    // Four pixels apart at least: touching labels read as one.
    expect(boxes.filter((b, i) => i > 0 && b.left < (boxes[i - 1]?.right ?? 0) + 4)).toEqual([]);
  });
}

for (const [width, spacing] of [[320, '0'], [320, '0.08em'], [390, '0'], [390, '0.08em'], [1280, '0']] as const) {
  test(`at ${String(width)}, every expiry is whole on the screen${spacing === '0' ? '' : ', glyphs widened'}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-certmanager');
    await expect(page.locator('[data-cert]').first()).toBeVisible();
    // The longest words an expiry has, a certificate forgotten for years.
    await page.locator('[data-days] > span').first().evaluate((e, wider) => {
      e.textContent = 'expired 1234 days ago';
      // A machine without this one's font may draw a wider one.
      (e.closest('table') as HTMLElement).style.letterSpacing = wider;
    }, spacing);
    const cut = await page.locator('[data-days] > span').evaluateAll((all) =>
      all
        .filter((e) => {
          const edge = (e.closest('table')?.parentElement as Element).getBoundingClientRect().right;
          return e.scrollWidth > e.clientWidth || e.getBoundingClientRect().right > edge || e.getClientRects().length !== 1;
        })
        .map((e) => e.textContent),
    );
    expect(cut).toEqual([]);
  });
}

for (const width of [768, 800, 1000, 1024, 1280]) {
  test(`at ${String(width)}, when a job last failed is one line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubecron');
    const last = page.locator('table span', { hasText: /^last .+ ago$/ });
    await expect(last.first()).toBeVisible();
    const drawn = await last.evaluateAll((all) =>
      all.map((e) => {
        const cell = (e.closest('td') as Element).getBoundingClientRect();
        const box = e.getBoundingClientRect();
        return { tall: box.height > 1.5 * parseFloat(getComputedStyle(e).lineHeight), past: box.right > cell.right + 0.5 };
      }),
    );
    expect(drawn.filter((d) => d.tall || d.past)).toEqual([]);
  });
}

/* Five extras' tables on a tablet: nothing past the edge, and what each page
 * is opened for among the columns left; at 1280 px, the others are back. */
const TABLES = [
  { scene: 'kubeadjust', kept: ['Requests vs use', 'CPU idle', 'Memory idle', 'Findings'], wide: ['CPU requested', 'Memory requested'], under: true },
  { scene: 'runtime', kept: ['Memory: heap, room outside it, limit', 'Risk'], wide: ['Why Java'], under: true },
  { scene: 'certmanager', kept: ['Expires', 'State', 'Issuer'], wide: ['Names'], under: false },
  { scene: 'storage', kept: ['Used', 'Size', 'State', 'Last snapshot'], wide: ['Mounted by', 'Class', 'Age'], under: true },
  { scene: 'storage-orphans', kept: ['State', 'Size'], wide: [], under: true },
  { scene: 'security', kept: ['Severity', 'C · H · M · L', 'Config', 'Secrets', 'Exposed'], wide: ['Signature', 'Components'], under: true },
];
for (const { scene, kept, wide, under } of TABLES) {
  for (const width of [768, 820, 1000, 1024, 1280]) {
    test(`at ${String(width)}, no table of ${scene} is wider than its page`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}`);
      await expect(page.locator('table tbody tr').first()).toBeVisible();
      const tables = await page.locator('table').evaluateAll((all) =>
        all.map((t) => {
          const box = t.parentElement as Element;
          return {
            past: Math.max(0, box.scrollWidth - box.clientWidth),
            columns: [...t.querySelectorAll('thead th')].filter((h) => h.getBoundingClientRect().width > 0).map((h) => h.textContent),
          };
        }),
      );
      expect(tables.map((t) => t.past)).toEqual(tables.map(() => 0));
      // Shown while its column is not, as a finger has no tooltip.
      const all = await page.locator('[data-under]').count();
      expect(all > 0).toBe(under);
      await expect(page.locator('[data-under]:visible')).toHaveCount(width < 1280 ? all : 0);
      if (scene === 'security' && width < 1280) await expect(page.locator('[data-workload-row] [data-under]').first()).toHaveText(/^Signature (Pass|Fail|Skipped)$/);
      expect(tables[0]?.columns).toEqual(expect.arrayContaining(width < 1280 ? kept : [...kept, ...wide]));
    });
  }
}

/* A claim of a chart that repeats its own name is this long. */
const LONG = 'prometheus-example-monitoring-stack-prometheus-db-prometheus-example-0';
for (const scene of ['certmanager', 'storage', 'storage-orphans', 'storage-volumes', 'storage-classes']) {
  for (const width of [768, 860, 1000, 1024, 1280]) {
    test(`at ${String(width)}, names of 70 characters push no column of ${scene} out`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}`);
      await expect(page.locator('[data-name]').first()).toBeVisible();
      const past = await page.evaluate((long) => {
        for (const name of document.querySelectorAll('[data-name]')) {
          const text = document.createTreeWalker(name, NodeFilter.SHOW_TEXT).nextNode();
          if (text !== null) text.nodeValue = long;
        }
        return [...document.querySelectorAll('table')].map((t) => (t.parentElement === null ? -1 : t.parentElement.scrollWidth - t.parentElement.clientWidth));
      }, LONG);
      expect(past.length).toBeGreaterThan(0);
      expect(past).toEqual(past.map(() => 0));
    });
  }
}

/* A phone has the name and the figures; what else a row says is under its name. */
for (const [scene, columns] of [
  ['storage', ['Claim', 'Used', 'Size']],
  ['storage-orphans', ['Claim', 'Used', 'Size']],
  ['storage-volumes', ['Volume', 'Size']],
  ['storage-classes', ['Class']],
] as const) {
  for (const width of [320, 350, 360, 375, 390]) {
    test(`at ${String(width)}, ${scene} has no table to scroll and cuts nothing, long names included`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
      await expect(page.locator('[data-name]').first()).toBeVisible();
      const read = () =>
        page.locator('table').evaluateAll((all) =>
          all.map((t) => ({
            past: (t.parentElement as Element).scrollWidth - (t.parentElement as Element).clientWidth,
            cut: [...t.querySelectorAll('td, td *')].filter((e) => e.clientWidth > 0 && getComputedStyle(e).overflowX !== 'visible' && e.scrollWidth > e.clientWidth).map((e) => e.textContent),
            columns: [...t.querySelectorAll('thead th')].filter((h) => h.getBoundingClientRect().width > 0).map((h) => h.textContent),
          })),
        );
      const drawn = await read();
      expect(drawn[0]?.columns).toEqual(columns);
      expect(drawn.map(({ past, cut }) => ({ past, cut }))).toEqual(drawn.map(() => ({ past: 0, cut: [] })));
      await expect(page.locator('[data-narrow]').first()).toBeVisible();
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      // Letters a little wider than any font's leave each word whole too, but at 320 px, where a wide font has 6 px to spare.
      if (width > 320) await page.addStyleTag({ content: '* { letter-spacing: 0.5px }' });
      expect(await brokenWords(page)).toEqual([]);
      await page.locator('[data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).map((t) => t.past)).toEqual(drawn.map(() => 0));
    });
  }
}

/* A phone has the name and the days left; the issuer and the state are under the name. */
for (const width of [320, 344, 350, 360, 375, 390]) {
  test(`at ${String(width)}, the certificates have no table to scroll, and no word is cut into pieces`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-certmanager&welcome=off');
    await expect(page.locator('[data-cert]').first()).toBeVisible();
    const past = () => page.locator('table').evaluateAll((all) => all.map((t) => (t.parentElement as Element).scrollWidth - (t.parentElement as Element).clientWidth));
    expect(await past()).toEqual([0]);
    const columns = await page.locator('thead th').evaluateAll((all) => all.filter((h) => h.getBoundingClientRect().width > 0).map((h) => h.textContent));
    expect(columns).toEqual(['Certificate', 'Expires']);
    expect(await brokenWords(page)).toEqual([]);
    expect(await cutText(page)).toEqual([]);
    await page.locator('[data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
    expect(await past()).toEqual([0]);
  });
}
