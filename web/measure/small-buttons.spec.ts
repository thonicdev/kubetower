import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The buttons of a dialog on a phone: drawn 32px tall, 44px to a finger. */
test.use({ hasTouch: true });

for (const width of [320, 390]) {
  for (const [scene, press] of [
    ['dialog', null],
    ['dialog-typed', null],
    ['dialog-plain', null],
    ['settings-extra-open', 'Edit Kafka Explorer'],
  ] as const) {
    test(`at ${String(width)}, the buttons of ${scene} are small and take a finger`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${scene}`);
      if (press !== null) await page.getByRole('button', { name: press }).click();
      const dialog = page.getByRole('dialog');
      await dialog.waitFor();
      const foot = dialog.locator('[data-dialog-foot] > :last-child > :is(a, button)');
      // The plain one has its cross and no foot.
      if (scene === 'dialog-plain') await expect(foot).toHaveCount(0);
      else {
        await expect(foot).toHaveCount(2);
        await foot.last().scrollIntoViewIfNeeded();
        expect(await foot.evaluateAll((all) => [...new Set(all.map((e) => Math.round(e.getBoundingClientRect().height)))])).toEqual([32]);
        expect(await touchFaults(foot)).toEqual([]);
      }
      const cross = dialog.getByRole('button', { name: /^close/i });
      if (press === null) await expect(cross).toHaveCount(1);
      for (const one of await cross.all()) {
        const box = await one.boundingBox();
        expect([Math.round(box?.width ?? 0), Math.round(box?.height ?? 0)]).toEqual([32, 32]);
        expect(await touchFaults(one)).toEqual([]);
      }
      expect(await sideways(page)).toBe(0);
    });
  }

  test(`at ${String(width)}, a long title leaves the cross whole, and a foot on two lines keeps them apart`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=dialog-long');
    const dialog = page.getByRole('dialog');
    const cross = dialog.getByRole('button', { name: /^close/i });
    const box = await cross.boundingBox();
    expect([Math.round(box?.width ?? 0), Math.round(box?.height ?? 0)]).toEqual([32, 32]);
    expect(await touchFaults(cross)).toEqual([]);
    // The title is whole, on as many lines as it takes, and stops before the cross.
    const title = await dialog.getByRole('heading').evaluate((e) => ({ cut: e.scrollWidth - e.clientWidth, lines: e.getClientRects().length > 0 ? e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight) : 0, right: e.getBoundingClientRect().right }));
    expect(title.cut).toBe(0);
    expect(title.lines).toBeGreaterThanOrEqual(2);
    expect(title.right).toBeLessThanOrEqual((box?.x ?? 0) - 6);
    const foot = dialog.locator('[data-dialog-foot] > :last-child > button, [data-alternative]');
    await expect(foot).toHaveCount(3);
    // Words that fill a line at 320 leave room for Cancel at 390.
    if (width === 390) await foot.nth(1).evaluate((e) => { e.textContent += ' for good'; });
    await foot.last().scrollIntoViewIfNeeded();
    const rows = await foot.evaluateAll((all) => all.map((e) => ({ top: e.getBoundingClientRect().top, bottom: e.getBoundingClientRect().bottom })));
    expect(rows.map((r) => Math.round(r.bottom - r.top))).toEqual([32, 32, 32]);
    expect(Math.round((rows[1]?.top ?? 0) - (rows[0]?.bottom ?? 0))).toBe(12);
    expect(await touchFaults(foot)).toEqual([]);
    expect(await sideways(page)).toBe(0);
  });

  for (const [scene, open, button] of [
    ['console-whats-new-real-next', null, '[data-whats-new-done]'],
    ['settings-extra-open', 'Kafka Explorer', '[data-extra-preview-close]'],
  ] as const) {
    test(`at ${String(width)}, ${button} is small and takes a finger`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      // Under automation the console opens no What's new.
      await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'webdriver', { get: () => false }));
      await page.goto(`/?scene=${scene}`);
      if (open !== null) await page.getByRole('button', { name: open, exact: true }).click();
      const one = page.locator(button);
      expect(Math.round((await one.boundingBox())?.height ?? 0)).toBe(32);
      expect(await touchFaults(one)).toEqual([]);
    });
  }

  test(`at ${String(width)}, the two buttons of an application's page are small and take a finger`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-extra-argocd-app');
    const row = page.locator('main [data-argo-refresh-open], main [data-refresh]');
    await expect(row).toHaveCount(2);
    expect(await row.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().height)))).toEqual([32, 32]);
    expect(await touchFaults(row)).toEqual([]);
  });
}
