import { expect, test, type Page } from '@playwright/test';

import { drawnWrong } from './shot-alert.mjs';
import { SITE_LOG } from './site.fixture';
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
 *   nothing threw or failed to load, once the page has settled.
 */

/** How long a page is left once nothing on it reads: a request it makes later
 *  than its first picture is a miss too, as in `shot-site.mjs`. */
const SETTLE_MS = 500;

/** Nothing left reading, and the requests it made since: what the fixture did not answer. */
async function settledMisses(page: Page): Promise<string[]> {
  await page.waitForFunction(
    () => document.querySelector('[aria-busy="true"]') === null && !/Reading…|Probing/.test(document.body.innerText),
    undefined,
    { timeout: 15_000 },
  );
  await page.waitForTimeout(SETTLE_MS);
  return page.evaluate(() => (window as { __fixtureMisses?: string[] }).__fixtureMisses ?? []);
}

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

      const misses = await settledMisses(page);
      const sideways = await page.evaluate(() => {
        const doc = document.scrollingElement as HTMLElement;
        return doc.scrollWidth - doc.clientWidth;
      });
      expect(sideways, 'the document scrolls sideways by this many pixels').toBeLessThanOrEqual(0);
      expect(await page.evaluate(drawnWrong, shot.alert ?? null)).toBeUndefined();
      expect(misses, 'routes the fixture does not answer').toEqual([]);
      expect(broken, 'page errors and failed requests').toEqual([]);
    });
  }
}

test('a request, a socket or a stream the fixture does not answer is a miss, made after the page is drawn too (#634)', async ({ page }) => {
  for (const { scene, ready, clock } of SITE_SHOTS.filter((one) => ['site-pods', 'site-logs'].includes(one.scene))) {
    await page.clock.setFixedTime(new Date(clock));
    await page.goto(`/?scene=${scene}`);
    for (const selector of ready) await page.waitForSelector(selector, { timeout: 15_000 });
    await page.evaluate(() => {
      setTimeout(() => {
        void fetch('/api/late');
        new WebSocket('/api/ws/unknown');
        new EventSource('/api/other?follow=true');
      }, 200);
    });
    expect(await settledMisses(page), scene).toEqual(['GET /api/late', 'WS /api/ws/unknown', 'SSE /api/other?follow=true']);
  }
});

test('a log other than the one the scene has lines for is a miss, named', async ({ page }) => {
  for (const { scene, ready, clock } of SITE_SHOTS.filter((one) => one.scene === 'site-logs')) {
    await page.clock.setFixedTime(new Date(clock));
    await page.goto(`/?scene=${scene}`);
    for (const selector of ready) await page.waitForSelector(selector, { timeout: 15_000 });
    const { cluster, kind, namespace, name, container } = SITE_LOG;
    const own = { cluster, kind, namespace, name, container };
    const others = [...Object.keys(own).map((key) => ({ ...own, [key]: 'other' })), { ...own, previous: 'true' }];
    const asked = others.map((of) => `/api/logs?${new URLSearchParams(of).toString()}`);
    await page.evaluate((addresses) => {
      for (const address of addresses) new EventSource(address);
    }, asked);
    expect(await settledMisses(page)).toEqual(asked.map((address) => `SSE ${address}`));
  }
});

for (const [reading, said, busy] of [
  ['Reading…', 'Reading…', false],
  ['Probing', 'Probing', false],
  ['a busy part', '.', true],
] as const) {
  test(`a request made once a long read ends is a miss: ${reading}`, async ({ page }) => {
    for (const { scene, ready, clock } of SITE_SHOTS.filter((one) => one.scene === 'site-pods')) {
      await page.clock.setFixedTime(new Date(clock));
      await page.goto(`/?scene=${scene}`);
      for (const selector of ready) await page.waitForSelector(selector, { timeout: 15_000 });
      await page.evaluate(
        ({ text, isBusy, forMs }) => {
          const part = document.createElement('p');
          part.textContent = text;
          if (isBusy) part.setAttribute('aria-busy', 'true');
          document.body.append(part);
          setTimeout(() => {
            part.remove();
            void fetch('/api/late');
          }, forMs);
        },
        { text: said, isBusy: busy, forMs: SETTLE_MS * 3 },
      );
      expect(await settledMisses(page)).toEqual(['GET /api/late']);
    }
  });
}
