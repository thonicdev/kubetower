import { expect, test, type Page } from '@playwright/test';
import { touchFaults } from './touch';

/* Rules of the extras' pages that a phone, or a mouse, shows. */

async function open(page: Page, scene: string, width: number, first: string, press?: string): Promise<void> {
  await page.setViewportSize({ width, height: 900 });
  await page.goto(`/?scene=console-${scene}&welcome=off`);
  if (press !== undefined) await page.locator(press).first().click();
  await page.locator(first).first().waitFor();
  await page.waitForLoadState('networkidle');
}

/** What is drawn after each control: a finger's area, unseen, or nothing. */
const areas = (page: Page, at: string): Promise<string[]> => page.locator(at).evaluateAll((all) => all.map((e) => (getComputedStyle(e, '::after').content === 'none' ? 'none' : getComputedStyle(e, '::after').position)));

const PODS = { first: 'main [data-phone-list] [data-pod]', press: '[data-list-tab="pods"]' };
const ASK = 'main [data-phone-list] [data-pod] button';

test.describe('with a mouse, in a narrow window', () => {
  test('from and to of a pod have no area past their words', async ({ page }) => {
    await open(page, 'extra-netinspect', 390, PODS.first, PODS.press);
    const all = await areas(page, ASK);
    expect(all.length).toBeGreaterThan(1);
    expect(new Set(all)).toEqual(new Set(['none']));
    // Nor the room that keeps two areas apart.
    expect(await page.locator('main [data-phone-list]').first().evaluate((e) => getComputedStyle(e.parentElement as Element).paddingTop)).toBe('0px');
  });
});

for (const hasTouch of [false, true]) {
  test.describe(hasTouch ? 'with a finger' : 'with a mouse, in a narrow window', () => {
    test.use({ hasTouch });
    test(`the name of a namespace has ${hasTouch ? 'its area' : 'no area past its words'}`, async ({ page }) => {
      await open(page, 'extra-netinspect', 390, 'main [data-phone-list] [data-namespace]', '[data-list-tab="namespaces"]');
      const all = await areas(page, 'main [data-phone-list] [data-namespace] [data-name] button');
      expect(all.length).toBeGreaterThan(1);
      expect(new Set(all)).toEqual(new Set([hasTouch ? 'absolute' : 'none']));
    });
  });
}

test.describe('with a finger', () => {
  test.use({ hasTouch: true });

  test('from and to of a pod have their area, and the first name its room under the search', async ({ page }) => {
    await open(page, 'extra-netinspect', 390, PODS.first, PODS.press);
    expect(new Set(await areas(page, ASK))).toEqual(new Set(['absolute']));
    const name = page.locator(`${PODS.first} [data-name] a`).first();
    await name.evaluate((e) => {
      e.scrollIntoView({ block: 'center' });
    });
    expect(await touchFaults(name)).toEqual([]);
    expect(await page.locator('main [data-phone-list]').first().evaluate((e) => getComputedStyle(e.parentElement as Element).paddingTop)).toBe('4px');
  });

  test('a line of a rule ends after a comma', async ({ page }) => {
    await open(page, 'extra-netinspect-many', 320, 'main [data-phone-list] [data-policy]', '[data-list-tab="policies"]');
    const words = await page.locator('main [data-phone-list] [data-policy]').allTextContents();
    // A selector, a rule in and a rule out.
    for (const two of ['in (auth, monitoring)', 'app=scheduler, tier=batch', 'app=collector, tier=edge']) expect(words.join('\n')).toContain(two);
    expect(words.filter((text) => /,\S/.test(text))).toEqual([]);
  });

  test('the risk of a container goes under a name it would cut', async ({ page }) => {
    await open(page, 'extra-runtime-noted', 320, 'main [data-phone-list] [data-jvm-container]');
    const rows = await page.locator('main [data-phone-list] [data-name]').evaluateAll((all) =>
      all.map((name) => {
        const link = name.querySelector('a') as HTMLElement;
        const word = document.createRange();
        // One word with room for itself on a line, and none for a risk beside it.
        const room = (name.parentElement as Element).getBoundingClientRect().width - 16;
        link.style.whiteSpace = 'nowrap';
        link.textContent = 'm';
        do {
          link.textContent += 'm';
          word.selectNodeContents(link);
        } while (word.getBoundingClientRect().width < room - 16);
        link.style.whiteSpace = '';
        word.selectNodeContents(link);
        return {
          lines: new Set([...word.getClientRects()].map((r) => Math.round(r.top))).size,
          under: (name.nextElementSibling?.getBoundingClientRect().top ?? 0) >= name.getBoundingClientRect().bottom - 1,
        };
      }),
    );
    expect(rows.length).toBeGreaterThan(0);
    expect(rows.filter((row) => row.lines !== 1 || !row.under)).toEqual([]);
  });

  test("the risk of a group stands on the panel's own background, as in the table", async ({ page }) => {
    await open(page, 'extra-runtime-noted', 390, 'main [data-phone-list] [data-jvm-container]');
    const back = await page.locator('main section[data-jvm-group] > h2').evaluateAll((all) =>
      all.map((h2) => {
        const pill = h2.querySelector('[data-pill]')?.parentElement as Element;
        const panel = getComputedStyle(h2.closest('section')?.parentElement as Element).backgroundColor;
        return { on: getComputedStyle(pill).backgroundColor === panel, other: getComputedStyle(h2).backgroundColor !== panel };
      }),
    );
    expect(back.length).toBeGreaterThan(0);
    expect(back.filter((one) => !one.on || !one.other)).toEqual([]);
  });
});
