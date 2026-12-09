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
 * - nothing is drawn as a failure, and every route it asked for was answered.
 */

for (const shot of SITE_SHOTS.filter((one) => one.layout === true)) {
  for (const width of [1280, 390]) {
    test(`${shot.file} (${shot.scene}) at ${String(width)}: no sideways scroll, no failure`, async ({ page }) => {
      const unanswered: string[] = [];
      page.on('response', (response) => {
        const path = new URL(response.url()).pathname;
        if (response.status() >= 400 && (path.startsWith('/api/') || path.startsWith('/x/'))) unanswered.push(`${String(response.status())} ${path}`);
      });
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
      expect(unanswered).toEqual([]);
    });
  }
}
