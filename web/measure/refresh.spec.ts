import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The button that reads a page again, under a finger, on every extra's page
 * that has one: small, with a finger's 44px past the drawing, whole on the narrowest
 * phone and a common one, and the same width while it reads. */
const PAGES = [
  'argocd',
  'argocd-app',
  'certmanager',
  'events',
  'kafka-acls',
  'kafka-cluster',
  'kafka-group',
  'kafka-groups',
  'kafka-topic',
  'kubeadjust',
  'kubecron',
  'netinspect',
  'pending',
  'redis-instance',
  'runtime',
  'security',
  'security-workload',
  'storage',
].map((page) => `console-extra-${page}`);

/** Wider than the narrow phone with or without the button: the Security Center by its
 *  last view, `Compliance`, an application by its `Last sync` tab in a wider
 *  font, and a workload by its tabs and its row of severities. */
const WIDE = ['console-extra-argocd-app', 'console-extra-security', 'console-extra-security-workload'];

// Touch without `isMobile`, as phone.spec does.
test.use({ hasTouch: true });

for (const width of [320, 390]) for (const scene of [...PAGES, 'console-kubecron-job']) {
  test(`at ${String(width)}, Refresh on ${scene} takes a finger and keeps its width while it reads`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto(`/?scene=${scene}`);
    const buttons = page.locator('main [data-refresh]');
    await expect(buttons.last()).toBeEnabled();
    // A Kafka cluster reads itself and the view under it.
    const own = scene.endsWith('kafka-acls') || scene.endsWith('kafka-groups') ? 2 : 1;
    await expect(buttons).toHaveCount(own);
    const past = await sideways(page);
    if (!WIDE.includes(scene)) expect(past).toBe(0);
    const button = buttons.last();
    await expect(button).toHaveText('Refresh');
    await expect(button.locator('svg')).toBeVisible();
    const rest = await button.boundingBox();
    expect(Math.round(rest?.width ?? 0)).toBeGreaterThanOrEqual(44);
    expect(Math.round(rest?.height ?? 0)).toBe(32);
    await button.evaluate((e) => e.scrollIntoView({ block: 'center' }));
    expect(await touchFaults(button)).toEqual([]);
    expect((rest?.x ?? 0) + (rest?.width ?? 0)).toBeLessThanOrEqual(width);
    // No answer comes any more, so the read stays under way.
    await page.evaluate(() => {
      window.fetch = () => new Promise(() => undefined);
    });
    await button.click();
    await expect(button).toHaveAttribute('aria-busy', 'true');
    await expect(button).toBeDisabled();
    await expect(button).toHaveText('Refresh');
    expect((await button.boundingBox())?.width).toBe(rest?.width);
    expect(await sideways(page)).toBe(past);
  });
}
