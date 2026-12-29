import { expect, test } from '@playwright/test';

/* Panels that fit their page: where scrollbars are drawn, as on Windows, a box
 * a few pixels too wide shows a bar under it. Headless Chromium hides them. */

test.use({ colorScheme: 'dark', launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

for (const [scene, ready, open] of [
  ['console-extra-pending-pod', '[data-matrix]'],
  ['console-extra-kubeadjust-namespace', '[data-apply]', '[data-commands]'],
  ['console-extra-netinspect-service', '[data-policy-copy]'],
  ['settings-kubeconfig-12', '[data-kubeconfig] [data-context]'],
  ['console-extra-security-workload', '[data-cves]'],
  ['console-extra-security-sbom', '[data-sbom-images]'],
] as const) {
  for (const width of [820, 1024, 1280]) {
    test(`${scene} scrolls no box sideways at ${String(width)}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=${scene}&welcome=off`);
      await page.locator(ready).first().waitFor();
      if (open !== undefined) {
        await page.locator(`${open} > summary`).click();
        await page.locator(`${open} pre`).first().waitFor();
      }
      const wide = () =>
        page.evaluate(() =>
          [...document.querySelectorAll('*')]
            .filter((el) => /auto|scroll/.test(getComputedStyle(el).overflowX) && el.scrollWidth > el.clientWidth)
            .map((el) => `${el.tagName} ${String(el.scrollWidth - el.clientWidth)}px ${(el.textContent ?? '').slice(0, 40)}`),
        );
      await expect.poll(wide).toEqual([]);
    });
  }
}

// A phone has no hover, and its tables scroll in their frame: a text is not cut there to spare the scroll.
for (const [scene, cell] of [
  ['console-extra-security-workload', '[data-container] td:nth-child(2)'],
  ['console-extra-security-sbom', '[data-sbom-image] td:nth-child(2)'],
] as const) {
  test(`${scene} keeps an image whole at 390px`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/?scene=${scene}&welcome=off`);
    await page.locator(cell).first().waitFor();
    expect(await page.locator(cell).evaluateAll((all) => all.filter((el) => el.scrollWidth > el.clientWidth).map((el) => el.textContent))).toEqual([]);
  });
}
