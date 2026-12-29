import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';

/* -------------------------------------------------------------------------- */
/* Settings › General: the Archive and Tools cards                            */
/* -------------------------------------------------------------------------- */

/** What is cut, or outside its card, of the two cards. */
async function cut(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = [];
    for (const card of document.querySelectorAll<HTMLElement>('[data-archive], [data-settings="tools"]')) {
      const edge = card.getBoundingClientRect().right;
      if (edge > document.documentElement.clientWidth) out.push('the card is wider than the screen');
      for (const el of card.querySelectorAll<HTMLElement>('*')) {
        const box = el.getBoundingClientRect();
        if (box.width === 0 || el.closest('.sr-only') !== null) continue;
        if (box.right > edge + 0.5) out.push(`outside: ${el.tagName} ${el.textContent.slice(0, 40)}`);
        if (el.tagName !== 'INPUT' && getComputedStyle(el).overflowX !== 'visible' && el.scrollWidth > el.clientWidth + 1)
          out.push(`cut: ${el.tagName} ${el.textContent.slice(0, 40)}`);
      }
    }
    return out;
  });
}

for (const width of [320, 390, 820, 1280]) {
  test(`at ${String(width)}, nothing of the Archive and Tools cards is cut, a pinned image included`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const scene of ['settings-node-shell', 'settings-mcp-on']) {
      await page.goto(`/?scene=${scene}`);
      await page.locator('[data-archive="ok"]').waitFor();
      await page.locator('[data-settings="tools"]').waitFor();
      expect(await cut(page), scene).toEqual([]);
      // The kubeconfig list, drawn on the desktop's scene only, is still too
      // wide at 320: there the check is the two cards' alone.
      if (scene === 'settings-node-shell' || width > 320) expect(await sideways(page), scene).toBe(0);
    }
  });
}

test.describe('under a finger', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test('every control of the two cards is 44 px at least', async ({ page }) => {
    await page.goto('/?scene=settings-mcp-on');
    await page.locator('[data-settings="mcp"]').waitFor();
    await page.locator('select[name="retentionDays"]').selectOption({ index: 0 });
    await page.locator('input[name="image"]').fill('debian:13');
    const small = await page.evaluate(() => {
      const out: string[] = [];
      const controls = document.querySelectorAll<HTMLElement>(
        '[data-archive] :is(button, select, input, a), [data-settings="tools"] :is(button, select, input, a)',
      );
      for (const el of controls) {
        // A name whose detail is a tap away is text; its own size is DetailTip's.
        if (el.closest('[data-detail-tip]') !== null) continue;
        const box = el.getBoundingClientRect();
        // What takes the press, the invisible margin around a switch included:
        // it is placed from inside the border.
        const reach = getComputedStyle(el, '::after');
        const more = reach.position === 'absolute' && reach.content !== 'none';
        const w = more ? el.clientWidth - parseFloat(reach.left) - parseFloat(reach.right) : box.width;
        const h = more ? el.clientHeight - parseFloat(reach.top) - parseFloat(reach.bottom) : box.height;
        if (w < 43.5 || h < 43.5) out.push(`${el.tagName} ${el.getAttribute('aria-label') ?? el.textContent}: ${String(w)}x${String(h)}`);
      }
      return { out, count: controls.length };
    });
    expect(small.count).toBeGreaterThan(6);
    expect(small.out).toEqual([]);
  });
});
