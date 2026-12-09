import { expect, test } from '@playwright/test';

import { drawnWrong } from './shot-alert.mjs';
import { SITE_SHOTS } from './site-shots.mjs';

/* -------------------------------------------------------------------------- */
/* The website's scenes (#452)                                                */
/* -------------------------------------------------------------------------- */

/**
 * Every scene `shot-site.mjs` photographs that this harness drew for the site
 * (`layout: true` in `site-shots.mjs`), opened at 1280 and at 390 as a person
 * would, its dock opened where the picture has one:
 *
 * - the page scrolls sideways nowhere;
 * - nothing is drawn as a failure, every route it asked for was answered, and
 *   nothing threw or failed to load.
 */

for (const shot of SITE_SHOTS.filter((one) => one.layout === true)) {
  for (const width of [1280, 390]) {
    test(`${shot.file} (${shot.scene}) at ${String(width)}: no sideways scroll, no failure`, async ({ page }) => {
      // Routes the fixture does not answer are noted by the harness's shims
      // (`recordMiss`): what they answer never reaches the network.
      const broken: string[] = [];
      page.on('pageerror', (error) => broken.push(`page error: ${error.message.split('\n')[0] ?? ''}`));
      page.on('requestfailed', (request) => broken.push(`request failed: ${request.method()} ${request.url()}`));
      await page.clock.setFixedTime(new Date(shot.clock));
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${shot.scene}`);
      for (const selector of shot.ready) await page.waitForSelector(selector, { timeout: 15_000 });
      if (shot.act !== undefined) await shot.act(page);

      const sideways = await page.evaluate(() => {
        const doc = document.scrollingElement as HTMLElement;
        return doc.scrollWidth - doc.clientWidth;
      });
      expect(sideways, 'the document scrolls sideways by this many pixels').toBeLessThanOrEqual(0);
      expect(await page.evaluate(drawnWrong, shot.alert ?? null)).toBeUndefined();
      const misses = await page.evaluate(() => (window as { __fixtureMisses?: string[] }).__fixtureMisses ?? []);
      expect(misses, 'routes the fixture does not answer').toEqual([]);
      expect(broken, 'page errors and failed requests').toEqual([]);
    });
  }
}
