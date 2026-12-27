import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* -------------------------------------------------------------------------- */
/* Settings › General's kubeconfig list (#450)                                */
/* -------------------------------------------------------------------------- */

/**
 * `?scene=settings-kubeconfig-3` and `-12`: three kubeconfigs, and twelve. At
 * 1280 and 390, in the dark theme:
 *
 * - three draw every row, no search field, no fade;
 * - twelve draw a frame about five rows tall that scrolls, the header kept
 *   in view, the fade until the end is reached, and the search field;
 * - the page draws no sideways scroll.
 */

test.use({ colorScheme: 'dark' });

async function open(page: Page, scene: string, width: number): Promise<void> {
  await page.setViewportSize({ width, height: 844 });
  await page.goto(`/?scene=${scene}`);
  await page.waitForSelector('[data-kubeconfig-list] tbody tr');
}

async function measure(page: Page): Promise<{ sideways: number; frame: number; content: number; row: number; head: number; search: boolean; more: boolean }> {
  const wide = await sideways(page);
  const read = await page.evaluate(() => {
    const frame = document.querySelector<HTMLElement>('[data-kubeconfig-list]') as HTMLElement;
    return {
      frame: frame.clientHeight,
      content: frame.scrollHeight,
      row: (frame.querySelector('tbody tr') as HTMLElement).getBoundingClientRect().height,
      head: (frame.querySelector('thead') as HTMLElement).getBoundingClientRect().height,
      search: document.querySelector('[data-kubeconfig="ok"] input[type="search"]') !== null,
      more: document.querySelector('[data-kubeconfig-more]') !== null,
    };
  });
  return { sideways: wide, ...read };
}

for (const width of [1280, 390]) {
  test(`three kubeconfigs at ${String(width)}: every row, no search, no fade`, async ({ page }) => {
    await open(page, 'settings-kubeconfig-3', width);
    const m = await measure(page);
    expect(m.sideways).toBeLessThanOrEqual(0);
    expect(m.content).toBeLessThanOrEqual(m.frame + 1);
    expect(m.search).toBe(false);
    expect(m.more).toBe(false);
  });

  test(`twelve kubeconfigs at ${String(width)}: a frame about five rows tall that scrolls`, async ({ page }) => {
    await open(page, 'settings-kubeconfig-12', width);
    await expect(page.locator('[data-kubeconfig-more]')).toHaveCount(1);
    const m = await measure(page);
    expect(m.sideways).toBeLessThanOrEqual(0);
    expect(m.search).toBe(true);
    const rows = (m.frame - m.head) / m.row;
    expect(rows).toBeGreaterThanOrEqual(4.5);
    expect(rows).toBeLessThanOrEqual(6.5);
    expect(m.content).toBeGreaterThan(m.frame);

    // The header stays at the frame's top once scrolled.
    const frame = page.locator('[data-kubeconfig-list]');
    const top = await frame.evaluate((el) => el.getBoundingClientRect().top);
    await frame.evaluate((el) => {
      el.scrollTop = el.scrollHeight;
    });
    await expect(page.locator('[data-kubeconfig-more]')).toHaveCount(0);
    const head = await page.locator('[data-kubeconfig-list] thead').evaluate((el) => el.getBoundingClientRect().top);
    expect(Math.abs(head - top)).toBeLessThanOrEqual(1);
  });
}
