import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/** How far what the header holds goes past it, in pixels. */
const pastHeader = (page: Page): Promise<number> =>
  page.locator('main [data-page-header]').evaluate((header) => {
    const edge = header.getBoundingClientRect().right;
    return Math.max(0, ...[...header.querySelectorAll('*')].map((one) => Math.round(one.getBoundingClientRect().right - edge)));
  });

/** The pages that show one thing out of a list, in the whole console: each has the one way back, before its title. */
const PAGES = ['extra-cnpg-cluster', 'extra-cnpg-cluster-unread', 'extra-kafka-cluster', 'extra-kafka-cluster-unread', 'extra-kafka-topic', 'extra-kafka-group', 'extra-argocd-app', 'kubecron-job', 'extra-pending-pod'];

for (const [what, hasTouch, side, width] of [['a mouse', false, 32, 1280], ['a finger', true, 44, 320]] as const) {
  test.describe(`the way back, to ${what}`, () => {
    test.use({ hasTouch });
    for (const scene of PAGES) {
      test(`of ${scene} at ${String(width)} is one, before the title, and covers nothing`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(`/?scene=console-${scene}&welcome=off`);
        const back = page.locator('main').getByRole('link', { name: 'Back', exact: true }).or(page.locator('main').getByRole('button', { name: 'Back', exact: true }));
        await expect(back).toHaveCount(1);
        await page.waitForLoadState('networkidle');
        const drawn = await back.evaluate((arrow) => {
          const box = arrow.getBoundingClientRect();
          const title = document.querySelector('main h1');
          const others = [...document.querySelectorAll('main :is(a, button, input, select)')].filter((e) => e !== arrow && e.checkVisibility());
          const over = others.filter((e) => {
            const b = e.getBoundingClientRect();
            return b.left < box.right - 0.5 && b.right > box.left + 0.5 && b.top < box.bottom - 0.5 && b.bottom > box.top + 0.5;
          });
          return {
            width: box.width,
            height: box.height,
            before: title !== null && (arrow.compareDocumentPosition(title) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0,
            left: title !== null && box.left < title.getBoundingClientRect().left,
            over: over.map((e) => e.textContent),
          };
        });
        expect(drawn).toMatchObject({ before: true, left: true, over: [] });
        expect(Math.round(drawn.width)).toBeGreaterThanOrEqual(side);
        expect(Math.round(drawn.height)).toBeGreaterThanOrEqual(side);
        // The table of an application's resources is wider than the smallest phone, whatever is above it.
        expect(await (scene === 'extra-argocd-app' ? pastHeader(page) : sideways(page))).toBe(0);
      });
    }
  });
}

/** The buttons at its right leave the name less room than it asks for. */
for (const width of [320, 640, 820, 1280]) {
  test(`a long application's name is whole at ${String(width)}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-argocd-app-long&welcome=off');
    const title = page.locator('main h1');
    await expect(title).toHaveText(/^storefront-.*-preview$/);
    expect(await title.evaluate((one) => one.scrollWidth - one.clientWidth)).toBeLessThanOrEqual(0);
    expect(await pastHeader(page)).toBe(0);
  });
}
