import { expect, test, type Page } from '@playwright/test';
import { twiceAsLarge } from './larger';
import { sideways } from './sideways';
import { brokenWords } from './words';

test.use({ hasTouch: true });

/* Security Center and Network Inspector with larger text: no view passes the
 * screen of a phone, and no word its frame. The matrix scrolls in its own frame. */
const VIEWS = [
  'security', 'security-rbac', 'security-policies', 'security-policy', 'security-compliance', 'security-workload', 'security-sbom', 'security-large',
  'netinspect', 'netinspect-many', 'netinspect-namespace', 'netinspect-service', 'netinspect-pod', 'netinspect-uis',
];
const FONTS = [
  ['its own font', ''],
  ['a wide font', ":root { --font-sans: 'DejaVu Sans', Verdana, sans-serif !important; --font-mono: 'DejaVu Sans Mono', monospace !important; }"],
] as const;
/** The words that run past the frame they are in: the nearest box with a border at its right, unless one between cuts or scrolls them. */
const pastFrame = (page: Page): Promise<string[]> =>
  page.evaluate(() => {
    const out: string[] = [];
    const all = document.createTreeWalker(document.querySelector('main') ?? document.body, NodeFilter.SHOW_TEXT);
    for (let text = all.nextNode(); text !== null; text = all.nextNode()) {
      if (text.textContent?.trim() === '' || text.parentElement?.closest('.sr-only, svg, option') != null) continue;
      for (let box = text.parentElement; box !== null && box.tagName !== 'MAIN'; box = box.parentElement) {
        const look = getComputedStyle(box);
        const edge = box.getBoundingClientRect().right - parseFloat(look.borderRightWidth);
        if (look.display !== 'inline' && look.overflowX !== 'visible') break;
        if (parseFloat(look.borderRightWidth) === 0) continue;
        const range = document.createRange();
        range.selectNodeContents(text);
        const past = Math.max(...[...range.getClientRects()].map((r) => r.right)) - edge;
        if (past > 0.5) out.push(`${text.textContent?.trim().slice(0, 40) ?? ''}: ${past.toFixed(1)}`);
        break;
      }
    }
    return out;
  });

const SPACE = 'storefront-recommendation-engine-background-worker-canary-eu-w3';

for (const width of [320, 390]) {
  for (const view of VIEWS) {
    test(`at ${String(width)} with the letters twice as large, ${view} keeps within the screen`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=console-extra-${view}&welcome=off`);
      await page.locator('main :is([data-row-key], [data-tiles], svg, table)').first().waitFor();
      await page.waitForLoadState('networkidle');
      await twiceAsLarge(page, 'the letters');
      for (const [font, style] of FONTS) {
        if (style !== '') await page.addStyleTag({ content: style });
        expect(await sideways(page), font).toBe(0);
        expect(await pastFrame(page), font).toEqual([]);
        // The name of a source ends its lines between its words.
        expect((await brokenWords(page)).filter((word) => /Cluster|Report|Critical|Exposed/.test(word)), font).toEqual([]);
      }
    });
  }

  test(`at ${String(width)} a namespace of 63 letters keeps its menu within the screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-extra-netinspect&welcome=off');
    const menu = page.locator('main [data-namespace-menu]');
    await menu.waitFor();
    await menu.evaluate((e, name) => e.append(new Option(name, name)), SPACE);
    expect(await sideways(page)).toBe(0);
    const box = await menu.boundingBox();
    expect((box?.x ?? width) + (box?.width ?? width)).toBeLessThanOrEqual(width);
  });
}

/* At the size everyone has, two tiles of Security Center are side by side. */
test('at 320 and 390 the tiles of Security Center are two by two', async ({ page }) => {
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-extra-security&welcome=off');
    const tiles = page.locator('main [data-tile]');
    await tiles.first().waitFor();
    const tops = await tiles.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(tops[0]).toBe(tops[1]);
    expect(tops[2]).toBeGreaterThan(tops[1] ?? 0);
  }
});
