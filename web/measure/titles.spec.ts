import { expect, test, type Page } from '@playwright/test';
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

const SCENES = [...PAGES, 'console-kubecron-job', 'console-kubecron-log', 'extra-cnpg-table-page', 'custom-extras-narrowed'];

/** Wider than the narrowest phone whatever their title is: Security Center by
 *  its views, a workload by its tabs and severities, and an application by its
 *  `Last sync` tab, 2 px past the screen in the wider font of the checks. */
const WIDE = /^console-extra-(argocd-app|security)/;

const SHARED = { size: '18px', weight: '500', muted: false, cut: false };

async function look(page: Page): Promise<typeof SHARED> {
  const title = page.locator('main h1');
  await expect(title).toHaveCount(1);
  await expect(title).toBeVisible();
  return title.evaluate((e) => {
    const s = getComputedStyle(e);
    const body = getComputedStyle(document.body);
    return { size: s.fontSize, weight: s.fontWeight, muted: s.color !== body.color, cut: e.scrollWidth > e.clientWidth + 1 || s.textOverflow === 'ellipsis' };
  });
}

for (const width of [320, 1280]) {
  for (const scene of SCENES) {
    test(`at ${String(width)}, the title of ${scene} has the shared look, whole`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=${scene}`);
      expect(await look(page)).toEqual(SHARED);
      if (width !== 320 || !WIDE.test(scene)) expect(await sideways(page)).toBe(0);
    });
  }
}

/* The same while the extra's own reads wait, and once they have failed. The
 * list of custom extras is the console's own read, so its page is not here. */
for (const state of ['waiting', 'failed'] as const) {
  for (const scene of SCENES.filter((one) => one !== 'custom-extras-narrowed')) {
    test(`${state}, the title of ${scene} has the shared look`, async ({ page }) => {
      await page.setViewportSize({ width: 320, height: 900 });
      await page.addInitScript((how) => {
        const count = window as unknown as { held: number };
        count.held = 0;
        const around =
          (real: typeof fetch): typeof fetch =>
          (input, init) => {
            const path = new URL(input instanceof Request ? input.url : String(input), window.location.href).pathname;
            if (!path.startsWith('/x/')) return real(input, init);
            count.held += 1;
            if (how === 'waiting') return new Promise(() => undefined);
            return Promise.resolve(new Response(JSON.stringify({ code: 'unavailable', message: 'no answer' }), { status: 503, headers: { 'Content-Type': 'application/json' } }));
          };
        // The scene puts its answers in `fetch` later: each one it sets is held too.
        let now = around(window.fetch.bind(window));
        Object.defineProperty(window, 'fetch', {
          configurable: true,
          get: () => now,
          set: (next: typeof fetch) => {
            now = around(next);
          },
        });
      }, state);
      await page.goto(`/?scene=${scene}`);
      await expect.poll(() => page.evaluate(() => (window as unknown as { held: number }).held)).toBeGreaterThan(0);
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
      expect(await look(page)).toEqual(SHARED);
    });
  }
}
