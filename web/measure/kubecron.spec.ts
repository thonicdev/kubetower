import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { brokenWords, cutText } from './words';

const LONG = 'nightly-export-of-every-invoice-to-the-accounting-archive-of-the-region';

/* KubeCron in the whole console: its table and its timeline fit their room. */
for (const scene of ['extra-kubecron', 'extra-kubecron-odd']) {
  for (const width of [320, 390, 820, 1280]) {
    test(`at ${String(width)}, ${scene} scrolls no box sideways and cuts nothing, long names included`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await expect(page.locator('[data-heatmap-weeks]')).toBeVisible();
      await expect(page.locator('[data-cronjob]').first()).toBeVisible();
      const read = () =>
        page.evaluate(() => {
          const table = document.querySelector('[data-cronjob]')?.closest('table') as HTMLElement;
          const weeks = document.querySelector('[data-heatmap-weeks]') as HTMLElement;
          return {
            table: (table.parentElement as HTMLElement).scrollWidth - (table.parentElement as HTMLElement).clientWidth,
            weeks: weeks.scrollWidth - weeks.clientWidth,
            cut: [...table.querySelectorAll('td, td *')].filter((e) => e.clientWidth > 0 && getComputedStyle(e).overflowX !== 'visible' && e.scrollWidth > e.clientWidth).map((e) => e.textContent),
          };
        });
      expect(await read()).toEqual({ table: 0, weeks: 0, cut: [] });
      const columns = await page.locator('[data-cronjob]').first().locator('td:visible').count();
      if (width < 640) expect(columns).toBe(3);
      await page.locator('[data-name]').evaluateAll((all, long) => all.forEach((e) => (e.textContent = long)), LONG);
      expect((await read()).table).toBe(0);
    });
  }
}

test('at 390, the timeline goes back by the weeks it shows, to the first', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=console-extra-kubecron&welcome=off');
  const box = page.locator('[data-heatmap-weeks]');
  await expect(box).toBeVisible();
  const weeks = Number(await box.getAttribute('data-heatmap-weeks'));
  expect(weeks).toBeGreaterThan(10);
  expect(weeks).toBeLessThan(30);
  const first = () => page.locator('[data-day]').first().getAttribute('data-day');
  const newest = await first();
  await page.getByRole('button', { name: 'Earlier' }).click();
  expect((await first())! < newest!).toBe(true);
});

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and no table goes past its box. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['extra-kubecron', 'extra-kubecron-odd', 'kubecron-job']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      // The one it is about, whole.
      expect(await page.locator('main h1').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0).map((e) => e.textContent))).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
    });
  }
}

for (const [width, lines] of [[320, 3], [390, 2]] as const) {
  test(`at ${String(width)} in the console, the counts have the width, and the button leaves the name alone`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubecron&welcome=off');
    await page.locator('main [data-filters]').waitFor();
    const drawn = await page.evaluate(() => {
      const name = document.querySelector('main h1') as Element;
      const letters = document.createRange();
      letters.selectNodeContents(name);
      const button = [...document.querySelectorAll('main button')].find((b) => /Refresh|Reading/.test(b.textContent)) as Element;
      return {
        lines: new Set([...document.querySelectorAll('main [data-filters] li')].map((e) => Math.round(e.getBoundingClientRect().top))).size,
        apart: button.getBoundingClientRect().left - letters.getBoundingClientRect().right,
        below: (document.querySelector('main [data-filters]') as Element).getBoundingClientRect().top - button.getBoundingClientRect().bottom,
      };
    });
    expect(drawn.lines).toBeLessThanOrEqual(lines);
    expect(drawn.apart).toBeGreaterThan(0);
    expect(drawn.below).toBeGreaterThanOrEqual(-4);
  });
}

/** The runs of a picked day, with names as long as Kubernetes takes them: read within their section, the log folded or not.
 *  On a phone the name has the whole width, under the time and the status. */
for (const width of [320, 390, 768]) {
  test(`at ${String(width)} in the console, the runs of a day are within their section`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kubecron&welcome=off');
    await page.locator('[data-heatmap-weeks]').waitFor();
    await page.evaluate(() => {
      const real = window.fetch.bind(window);
      const run = (id: string, status: string) => ({
        id, status, namespace: 'payments-reconciliation-europe-west', cronJob: 'nightly-warehouse-reconciliation-export-to-reporting', pod: `pod-${id}`, trigger: 'schedule',
        startedAt: '2026-12-01T06:33:00Z', exitCode: status === 'failed' ? 137 : 0, retryCount: 0, logSizeBytes: 4096, durationMs: 95_000, maxCpuMillicores: 1200, maxMemoryBytes: 980 * 1048576,
      });
      window.fetch = (input, init) =>
        (input instanceof Request ? input.url : String(input)).includes('/kubecron/days/')
          ? Promise.resolve(new Response(JSON.stringify({ day: '', runs: [run('run-0', 'succeeded'), run('run-1', 'failed')], partial: [], unread: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
          : real(input, init);
    });
    await page.locator('[data-day] button').first().click();
    const day = page.locator('[data-day-runs]');
    await expect(day.locator('[data-run]')).toHaveCount(2);
    const past = () =>
      day.evaluate((section) => {
        const edge = section.getBoundingClientRect().right;
        return [...section.querySelectorAll('*')].filter((one) => one.getClientRects().length > 0 && one.getBoundingClientRect().right > edge + 0.5 && one.closest('pre') === null).map((one) => one.textContent);
      });
    const said = day.getByText(/^(succeeded|failed)$/).filter({ visible: true });
    for (const log of ['folded', 'open']) {
      if (log === 'open') await day.locator('[data-log-toggle]').first().click();
      expect(await past(), `log ${log}`).toEqual([]);
      expect(await said.allTextContents(), `log ${log}`).toEqual(['succeeded', 'failed']);
      expect(await sideways(page), `log ${log}`).toBe(0);
    }
    if (width === 768) return;
    const runs = await day.locator('[data-run]').evaluateAll((all) =>
      all.map((row) => {
        const [time, name, status] = [...row.children].map((cell) => cell.getBoundingClientRect());
        if (time === undefined || name === undefined || status === undefined) throw new Error('no run');
        const whole = row.getBoundingClientRect();
        // What is written in the row, not its cells: a cell of a set height lets its words out.
        const words = document.createRange();
        words.selectNodeContents(row);
        const out = Math.max(0, ...[...words.getClientRects()].map((line) => Math.round(line.bottom - whole.bottom)));
        return { out, oneLine: status.top < time.bottom && time.top < status.bottom, under: name.top >= Math.max(time.bottom, status.bottom) - 1, beside: Math.round(whole.width - name.width), after: Math.round(whole.right - status.right) };
      }),
    );
    expect(runs).toEqual([0, 1].map(() => ({ out: 0, oneLine: true, under: true, beside: 0, after: 0 })));
  });
}
