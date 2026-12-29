import { expect, test } from '@playwright/test';

/* What's new where scrollbars are drawn, as on Windows. Headless Chromium hides
 * them, and a check of the page alone says nothing of what scrolls inside the
 * dialog. */

test.use({ colorScheme: 'dark', launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

for (const width of [390, 820, 1280]) {
  test(`with releases not seen yet, the dialog draws no sideways scrollbar, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
    await page.goto('/?scene=console-whats-new-real-all');
    await expect(page.locator('[data-whats-new-done]')).toBeFocused();
    const read = () =>
      page.evaluate(() => {
        const [body, row] = ['[data-dialog-body]', '[data-whats-new-row]'].map((which) => document.querySelector<HTMLElement>(which));
        if (!body || !row) throw new Error('not drawn');
        const probe = document.createElement('div');
        probe.style.cssText = 'position:absolute;width:50px;height:50px;overflow:scroll';
        document.body.append(probe);
        const drawn = probe.offsetHeight - probe.clientHeight;
        probe.remove();
        return { drawn, beside: body.offsetWidth - body.clientWidth, wider: body.scrollWidth - body.clientWidth, underRow: row.offsetHeight - row.clientHeight, rowScrolls: row.scrollWidth > row.clientWidth };
      });
    const first = await read();
    // Not the proof of nothing: this browser draws its scrollbars, some releases are not seen, and the row is longer than the dialog.
    expect(first.drawn, 'any other bar of the console').toBe(8);
    expect(await page.locator('[data-whats-new-pick][data-unseen]').count()).toBeGreaterThan(10);
    expect(first.rowScrolls).toBe(true);
    expect({ wider: first.wider, underRow: first.underRow }).toEqual({ wider: 0, underRow: 0 });
    expect(first.beside, 'the bar beside the text').toBe(8);
    // The oldest release: the row is at its other end.
    await page.locator('[data-whats-new-pick][aria-selected="true"]').press('Home');
    await expect(page.locator('[data-whats-new-pick]').first()).toBeInViewport({ ratio: 0.99 });
    const { wider, underRow } = await read();
    expect({ wider, underRow }).toEqual({ wider: 0, underRow: 0 });
  });
}

for (const width of [390, 820, 1280]) {
  test(`the release just installed is alone, with no row and no arrows, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
    await page.goto('/?scene=console-whats-new-real-0110');
    await expect(page.locator('[data-whats-new-release]')).toHaveAttribute('data-whats-new-release', '0.11.0');
    await expect(page.locator('[data-whats-new-row], [data-whats-new-pick], [data-whats-new-head] button')).toHaveCount(0);
    expect(await page.locator('[data-dialog-body]').evaluate((body) => body.scrollWidth - body.clientWidth)).toBe(0);
  });
}

for (const width of [390, 1280]) {
  test(`opened from Settings › About, every release is there and no sideways scrollbar, at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
    await page.goto('/?scene=console-whats-new-real-infos');
    await expect(page.locator('[data-whats-new]')).toHaveCount(0);
    await page.locator('[data-whats-new-open]').click();
    expect(await page.locator('[data-whats-new-pick]').count()).toBeGreaterThan(10);
    const bars = await page.evaluate(() => ['[data-dialog-body]', '[data-whats-new-row]'].map((which) => {
      const box = document.querySelector<HTMLElement>(which);
      return box === null ? undefined : box.offsetHeight - box.clientHeight;
    }));
    expect(bars).toEqual([0, 0]);
  });
}
