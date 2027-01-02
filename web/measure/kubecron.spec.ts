import { expect, test, type Page } from '@playwright/test';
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

/** A page of KubeCron with one day picked, its runs in it under the names given: none of the figures of one still going. */
async function pickedDay(page: Page, width: number, namespace: string, cronJob: string, states: readonly string[] = ['succeeded', 'failed']) {
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/?scene=console-extra-kubecron&welcome=off');
  await page.locator('[data-heatmap-weeks]').waitFor();
  await page.evaluate(({ states, ...names }) => {
    const real = window.fetch.bind(window);
    const run = (id: string, status: string) => ({
      id, status, ...names, pod: `pod-${id}`, trigger: 'schedule',
      startedAt: '2026-12-01T06:33:00Z', retryCount: 0,
      ...(status === 'running' ? {} : { exitCode: status === 'failed' ? 137 : 0, logSizeBytes: 4096, durationMs: 95_000, maxCpuMillicores: 1200, maxMemoryBytes: 980 * 1048576 }),
    });
    window.fetch = (input, init) =>
      (input instanceof Request ? input.url : String(input)).includes('/kubecron/days/')
        ? Promise.resolve(new Response(JSON.stringify({ day: '', runs: states.map((status, i) => run(`run-${String(i)}`, status)), partial: [], unread: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
        : real(input, init);
  }, { namespace, cronJob, states });
  await page.locator('[data-day] button').first().click();
  const day = page.locator('[data-day-runs]');
  await expect(day.locator('[data-run]')).toHaveCount(states.length);
  return day;
}

/** The runs of a picked day, read within their section, the log folded or not, whatever their names.
 *  On a phone the name has the whole width, under the time and the status; from 640px on the runs
 *  are in columns, a log open beside them too. */
const NAMES = {
  'long names': ['payments-reconciliation-europe-west', 'nightly-warehouse-reconciliation-export-to-reporting'],
  'long names with no hyphen': ['n'.repeat(63), 'c'.repeat(52)],
  'names of one letter': ['a', 'b'],
} as const;
for (const width of [320, 390, 640, 768, 1024, 1280]) {
  for (const [said, [namespace, cronJob]] of Object.entries(NAMES)) {
    test(`at ${String(width)} in the console, the runs of a day are within their section, ${said}`, async ({ page }) => {
      const day = await pickedDay(page, width, namespace, cronJob);
      const past = () =>
        day.evaluate((section) => {
          const edge = section.getBoundingClientRect().right;
          return [...section.querySelectorAll('*')].filter((one) => one.getClientRects().length > 0 && one.getBoundingClientRect().right > edge + 0.5 && one.closest('pre') === null).map((one) => one.textContent);
        });
      const status = day.getByText(/^(succeeded|failed)$/).filter({ visible: true });
      for (const log of ['folded', 'open']) {
        if (log === 'open') await day.locator('[data-log-toggle]').first().click();
        await page.mouse.move(0, 0);
        const colors = () => day.locator('[data-run]').evaluateAll((all) => new Set(all.map((row) => getComputedStyle(row).backgroundColor)).size);
        await expect.poll(colors, `log ${log}, the run whose log is open has its color`).toBe(log === 'open' ? 2 : 1);
        expect(await past(), `log ${log}`).toEqual([]);
        expect(await status.allTextContents(), `log ${log}`).toEqual(['succeeded', 'failed']);
        expect(await sideways(page), `log ${log}`).toBe(0);
        // The roles as written: a role query gives a cell its role whatever its display, a browser does not.
        const roles = await day.locator('table, tbody, tr, td').evaluateAll((all) => [...new Set(all.map((one) => `${one.localName} ${one.getAttribute('role') ?? 'none'}`))].sort());
        expect(roles, `log ${log}`).toEqual(['table table', 'tbody rowgroup', 'td cell', 'tr row']);
        const runs = await day.locator('[data-run]').evaluateAll((all) =>
          all.map((row) => {
            const [time, name, state] = [...row.children].map((cell) => cell.getBoundingClientRect());
            if (time === undefined || name === undefined || state === undefined) throw new Error('no run');
            const whole = row.getBoundingClientRect();
            // What is written in the row, not its cells: a cell of a set height lets its words out.
            const words = document.createRange();
            words.selectNodeContents(row);
            const out = Math.max(0, ...[...words.getClientRects()].map((line) => Math.round(line.bottom - whole.bottom)));
            const columns = name.left >= time.right - 1 && state.left >= name.right - 1 && Math.abs(name.top - time.top) < 1 && Math.abs(state.top - time.top) < 1;
            const lines = state.top < time.bottom && time.top < state.bottom && name.top >= Math.max(time.bottom, state.bottom) - 1 && Math.abs(whole.width - name.width) < 1 && Math.abs(whole.right - state.right) < 1
              // The first line is as high as its words, not as a row of the table.
              && name.top - whole.top < 34;
            return { out, as: columns ? 'columns' : lines ? 'lines' : 'neither' };
          }),
        );
        expect(runs, `log ${log}`).toEqual([0, 1].map(() => ({ out: 0, as: width < 640 ? 'lines' : 'columns' })));
      }
    });
  }
}

/** The name leads to the CronJob, what is around it to the log: 44px for a finger, within the run's own lines
 *  whatever its state and its neighbor's: one still going has no figures under its name. */
const STATES = ['running', 'succeeded', 'running', 'running', 'failed', 'succeeded'] as const;
test.describe('on a phone in the console', () => {
  test.use({ hasTouch: true });
  for (const width of [320, 390, 600]) {
    for (const text of [16, 20, 24]) {
      test(`at ${String(width)}, text at ${String(text)}px, the name of a run has 44px for a finger, none of them the next run's`, async ({ page }) => {
        const day = await pickedDay(page, width, 'payments', 'invoice-export', STATES);
        await page.addStyleTag({ content: `html { font-size: ${String(text)}px !important }` });
        for (const [i, state] of STATES.entries()) {
          const run = await day.locator(`[data-run="run-${String(i)}"]`).evaluate((row) => {
            row.scrollIntoView({ block: 'center' });
            const whole = row.getBoundingClientRect();
            const of = (el: Element) => el.getBoundingClientRect();
            const at = (x: number) => Array.from({ length: Math.round(whole.height) }, (_, y) => document.elementFromPoint(x, whole.top + y + 0.5));
            const link = row.querySelector('a') as HTMLElement;
            const button = row.querySelector('button') as HTMLElement;
            const time = at(of(button).left + of(button).width / 2);
            return {
              finger: at(of(link).left + 4).filter((el) => el === link).length,
              time: time.filter((el) => el === button).length >= Math.floor(of(button).height) - 1,
              others: [...time, ...at(of(link).left + 4)].filter((el) => el?.matches('a, button') === true && !row.contains(el)).length,
            };
          });
          expect(run, `${String(i)}, ${state}`).toMatchObject({ time: true, others: 0 });
          expect(run.finger, `${String(i)}, ${state}`).toBeGreaterThanOrEqual(44);
        }
        // The upper part of the time of the run under one still going, by a finger.
        const time = await day.locator('[data-log-toggle="run-1"]').evaluate((el) => {
          el.scrollIntoView({ block: 'center' });
          return el.getBoundingClientRect().toJSON() as { x: number; y: number; width: number; height: number };
        });
        await page.touchscreen.tap(time.x + time.width / 2, time.y + time.height / 4);
        await expect(day.locator('[data-log-toggle="run-1"]')).toHaveAttribute('aria-pressed', 'true');
      });
    }
  }
});

/* The 44px of a run's name are a finger's, on a phone: a mouse, or a wider page, has the name alone. So is the height its cell keeps. */
for (const [width, hasTouch, area, kept] of [[390, false, 'none', false], [639, true, 'absolute', true], [640, true, 'none', false]] as const) {
  test.describe(hasTouch ? 'with a finger' : 'with a mouse', () => {
    test.use({ hasTouch });
    test(`at ${String(width)}, what is drawn over the name of a run is ${area}`, async ({ page }) => {
      const day = await pickedDay(page, width, 'payments', 'invoice-export');
      const drawn = await day.locator('[data-run] a').evaluateAll((all) => all.map((e) => (getComputedStyle(e, '::after').content === 'none' ? 'none' : getComputedStyle(e, '::after').position)));
      expect(drawn).toEqual([area, area]);
      const heights = await day.locator('[data-run] td:has(a)').evaluateAll((all) => all.map((e) => getComputedStyle(e).minHeight === '44px'));
      expect(heights).toEqual([kept, kept]);
    });
  });
}

/* A month's name is on the week of its first day, and starts with it. On the last week drawn it ends with it: the edge is at its right. */
test.describe('the names of the months', () => {
  const names = (page: Page) =>
    page.locator('[data-heatmap-weeks]').evaluate((box) => {
      const edge = box.getBoundingClientRect();
      const slots = [...box.querySelectorAll('[data-week]')];
      const said = slots
        .map((slot, week) => {
          const text = document.createRange();
          text.selectNodeContents(slot);
          const { left, right } = text.getBoundingClientRect();
          const own = slot.getBoundingClientRect();
          return { name: slot.textContent, week, left, right, own: week === slots.length - 1 ? right - own.right : left - own.left };
        })
        .filter((m) => m.name !== '');
      return {
        last: said.find((m) => m.week === slots.length - 1)?.name ?? '',
        out: said.filter((m) => m.left < edge.left || m.right > edge.right || Math.abs(m.own) > 0.5).map((m) => m.name),
        over: said.filter((m, i) => i > 0 && m.left <= (said[i - 1]?.right ?? 0)).map((m) => m.name),
        past: box.scrollWidth - box.clientWidth,
      };
    });
  // The first day of a month in the last week, then the day before it.
  for (const [day, last] of [
    ['2027-01-01', 'Jan'],
    ['2026-12-31', ''],
    ['2027-05-01', 'May'],
    ['2027-04-30', ''],
  ] as const) {
    for (const width of [320, 390]) {
      test(`on ${day} at ${String(width)}, each is whole over its week, in the weeks before as well`, async ({ page }) => {
        await page.clock.setFixedTime(new Date(`${day}T12:00:00Z`));
        await page.setViewportSize({ width, height: 900 });
        await page.goto('/?scene=console-extra-kubecron&welcome=off');
        await expect(page.locator('[data-heatmap-weeks]')).toBeVisible();
        const earlier = page.getByRole('button', { name: 'Earlier' });
        await expect(earlier).toBeVisible();
        expect(await names(page)).toEqual({ last, out: [], over: [], past: 0 });
        while ((await earlier.getAttribute('aria-disabled')) !== 'true') {
          await earlier.click();
          expect(await names(page)).toMatchObject({ out: [], over: [], past: 0 });
        }
      });
    }
  }
});
