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

  test(`at ${String(width)}, the two buttons of an application's page are small and take a finger`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-extra-argocd-app');
    const row = page.locator('main [data-argo-refresh-open], main [data-refresh]');
    await expect(row).toHaveCount(2);
    expect(await row.evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().height)))).toEqual([32, 32]);
    expect(await touchFaults(row)).toEqual([]);
  });
}
