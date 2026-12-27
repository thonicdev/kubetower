import { expect, test } from '@playwright/test';

/** `?scene=extra-netinspect`: the tiles that filter, pressed faster than they are drawn. */
test('no press on a tile is lost, however fast the next one follows', async ({ page }) => {
  await page.goto('/?scene=extra-netinspect');
  const idle = page.locator('[data-tile="idle"]');
  // In one go: nothing is drawn between two of them.
  const press = (times: number) =>
    idle.evaluate((e, n) => {
      for (let i = 0; i < n; i++) (e as HTMLElement).click();
    }, times);
  await press(1);
  await expect(idle).toHaveAttribute('aria-pressed', 'true');
  await press(2);
  // The address settles before it is read.
  await page.waitForTimeout(300);
  await expect(idle).toHaveAttribute('aria-pressed', 'true');
  await press(3);
  await expect(idle).toHaveAttribute('aria-pressed', 'false');
});
