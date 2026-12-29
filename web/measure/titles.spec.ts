import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* One title of the first level on every extra's page, all of one look, whole
 * on the narrowest phone. */
const PAGES = [
  'argocd',
  'argocd-app',
  'argocd-app-long',
  'certmanager',
  'cnpg',
  'cnpg-cluster',
  'dns',
  'events',
  'events-long',
  'kafka',
  'kafka-cluster',
  'kafka-group',
  'kafka-topic',
  'kubeadjust',
  'kubecron',
  'netinspect',
  'netinspect-pod',
  'pending',
  'pending-pod',
  'redis',
  'redis-instance',
  'runtime',
  'security',
  'security-workload',
  'storage',
].map((page) => `console-extra-${page}`);

/** Wider than the narrowest phone whatever their title is: an application by its
 *  last tab, Security Center by its views, a workload by its tabs and severities. */
const WIDE = /^console-extra-(argocd-app|security)/;

for (const width of [320, 1280]) {
  for (const scene of [...PAGES, 'console-kubecron-job', 'extra-cnpg-table-page']) {
    test(`at ${String(width)}, the title of ${scene} has the shared look, whole`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=${scene}`);
      const title = page.locator('main h1');
      await expect(title).toHaveCount(1);
      await expect(title).toBeVisible();
      const look = await title.evaluate((e) => {
        const s = getComputedStyle(e);
        const body = getComputedStyle(document.body);
        return { size: s.fontSize, weight: s.fontWeight, muted: s.color !== body.color, cut: e.scrollWidth > e.clientWidth + 1 || s.textOverflow === 'ellipsis' };
      });
      expect(look).toEqual({ size: '18px', weight: '500', muted: false, cut: false });
      if (width !== 320 || !WIDE.test(scene)) expect(await sideways(page)).toBe(0);
    });
  }
}
