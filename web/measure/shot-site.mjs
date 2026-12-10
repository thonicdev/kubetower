// The website's screenshots, drawn by the layout harness: one file per
// picture the site shows (`site-shots.mjs` lists them, with the scene and the
// size of each), written to `web/site-shots/`, or to the directory after
// `--out`.
//
// To regenerate, from `web/`:
//
//     pnpm shots:site                                (all of them)
//     pnpm shots:site clusters eks-nodes             (only those)
//     pnpm shots:site --out ../../kubetower-site/src/assets/screenshots
//
// It uses the harness on 5847 (or `SHOTS_PORT`) when one is already serving
// (`pnpm measure`), and otherwise starts one there and stops it at the end.
//
// The pictures are the same from one run to the next, so a regenerated file
// shows up in a diff only when the page changed: the clock is frozen at the
// instant the scene's fixture dates everything from, motion is reduced and
// animations are stopped, the viewport is the site's size at a device scale
// of 1 in UTC and en-US, the focus is taken off a terminal so its cursor does
// not blink, and the picture is written only once nothing on the page is still
// reading and two pictures taken a quarter of a second apart are the same.
// A page that shows a failure, or asks for a route the fixture does not
// answer, stops the script instead of being photographed.
//
// It lives in `measure/` so that `@playwright/test` resolves from `web/`.
import { spawn } from 'node:child_process';
import { mkdirSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { chromium } from '@playwright/test';

import { drawnWrong } from './shot-alert.mjs';
import { SITE_SHOTS } from './site-shots.mjs';

const WEB = join(dirname(fileURLToPath(import.meta.url)), '..');
const PORT = process.env.SHOTS_PORT ?? '5847';
const HARNESS = `http://127.0.0.1:${PORT}`;

const args = process.argv.slice(2);
let out = join(WEB, 'site-shots');
const asked = [];
for (let at = 0; at < args.length; at += 1) {
  if (args[at] === '--out') {
    const dir = args[at + 1];
    if (dir === undefined) {
      console.error('--out needs a directory');
      process.exit(2);
    }
    out = resolve(dir);
    at += 1;
  } else asked.push(args[at]);
}
const names = SITE_SHOTS.map((shot) => shot.file.replace(/\.png$/, ''));
for (const name of asked) {
  if (!names.includes(name)) {
    console.error(`no picture ${name}; one of ${names.join(', ')}`);
    process.exit(2);
  }
}
const shots = asked.length > 0 ? SITE_SHOTS.filter((shot) => asked.includes(shot.file.replace(/\.png$/, ''))) : SITE_SHOTS;

async function serving() {
  try {
    return (await fetch(HARNESS)).ok;
  } catch {
    return false;
  }
}

/** The harness, started here when none is serving; `undefined` when one was. */
async function harness() {
  if (await serving()) return undefined;
  const child = spawn(join(WEB, 'node_modules/.bin/vite'), ['-c', 'measure/vite.config.ts', '--port', PORT], {
    cwd: WEB,
    stdio: ['ignore', 'ignore', 'inherit'],
  });
  for (let tries = 0; tries < 120; tries += 1) {
    if (await serving()) return child;
    if (child.exitCode !== null) throw new Error(`the harness exited with ${String(child.exitCode)}`);
    await new Promise((done) => setTimeout(done, 250));
  }
  child.kill();
  throw new Error(`the harness did not answer on ${HARNESS}`);
}

const server = await harness();
// Painted in software, on one thread's schedule: with the GPU compositor a
// rail badge or a breadcrumb came out a shade apart from one run to the next.
const browser = await chromium.launch({
  args: ['--disable-gpu', '--disable-gpu-compositing', '--disable-partial-raster', '--force-color-profile=srgb'],
});
let failed = false;
mkdirSync(out, { recursive: true });
try {
  for (const shot of shots) {
    const context = await browser.newContext({
      viewport: shot.viewport,
      deviceScaleFactor: 1,
      reducedMotion: 'reduce',
      timezoneId: 'UTC',
      locale: 'en-US',
    });
    const page = await context.newPage();
    // A page that threw, or a request that never completed, is not the page
    // the picture is for. Routes the fixture does not answer are noted by the
    // harness's own shims (`recordMiss`), since nothing they answer goes over
    // the network for a listener here to see.
    const broken = [];
    page.on('pageerror', (error) => broken.push(`page error: ${error.message.split('\n')[0]}`));
    page.on('requestfailed', (request) => broken.push(`request failed: ${request.method()} ${request.url()} (${request.failure()?.errorText ?? '?'})`));
    const problems = async () => {
      const misses = await page.evaluate(() => window.__fixtureMisses ?? []);
      return [...broken, ...misses.map((miss) => `no fixture for ${miss}`)];
    };
    await page.clock.setFixedTime(new Date(shot.clock));
    try {
      await page.goto(`${HARNESS}/?scene=${shot.scene}`);
      for (const selector of shot.ready) await page.waitForSelector(selector, { timeout: 30_000 });
      if (shot.act !== undefined) await shot.act(page);
      await page.waitForFunction(
        () => document.querySelector('[aria-busy="true"]') === null && !/Reading…|Probing/.test(document.body.innerText),
        undefined,
        { timeout: 15_000 },
      );
    } catch (error) {
      console.error(`${shot.file} (${shot.scene}): ${error instanceof Error ? error.message.split('\n')[0] : String(error)}`);
      failed = true;
      await context.close();
      continue;
    }
    const before = await problems();
    const wrong = (await page.evaluate(drawnWrong, shot.alert ?? null)) ?? (before.length > 0 ? before.join('; ') : undefined);
    if (wrong !== undefined) {
      console.error(`${shot.file} (${shot.scene}): ${wrong}`);
      failed = true;
      await context.close();
      continue;
    }
    // Fonts, and then the picture once two in a row agree: a page still
    // painting (the rail's icons, a badge over them) is taken again rather
    // than written half-drawn.
    await page.evaluate(() => document.fonts.ready);
    let picture = await page.screenshot({ animations: 'disabled', caret: 'hide' });
    let settled = false;
    for (let tries = 0; tries < 20 && !settled; tries += 1) {
      await page.waitForTimeout(250);
      const again = await page.screenshot({ animations: 'disabled', caret: 'hide' });
      settled = again.equals(picture);
      picture = again;
    }
    if (!settled) {
      console.error(`${shot.file} (${shot.scene}): still changing after 5 s`);
      failed = true;
      await context.close();
      continue;
    }
    // Asked for while the picture settled, too.
    const after = await problems();
    if (after.length > 0) {
      console.error(`${shot.file} (${shot.scene}): ${after.join('; ')}`);
      failed = true;
      await context.close();
      continue;
    }
    const file = join(out, shot.file);
    writeFileSync(file, picture);
    console.log(`${file} ${String(Math.round(statSync(file).size / 1024))} KB`);
    await context.close();
  }
} finally {
  await browser.close();
  server?.kill();
}
if (failed) process.exit(1);
