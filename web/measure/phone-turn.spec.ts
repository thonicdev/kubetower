import { expect, test, type Page } from '@playwright/test';

/* A phone that is turned keeps the row being read, turn after turn. */
const UPRIGHT = [390, 844] as const;
const ASIDE = [844, 390] as const;

/** The row being read is noted a moment after the scroll. */
const turn = async (page: Page, [width, height]: readonly [number, number]): Promise<void> => {
  await page.setViewportSize({ width, height });
  await page.waitForTimeout(250);
};

const open = async (page: Page, scene: string, rows: string): Promise<void> => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/?scene=console-${scene}&welcome=off`);
  await page.locator(`main ${rows}`).first().waitFor();
  await page.waitForLoadState('networkidle');
};

/** The row at the middle of the window, and whether the page is at its top. */
const middle = (page: Page): Promise<{ key: string; top: boolean }> =>
  page.evaluate(() => {
    const drawn = [...document.querySelectorAll('main [data-row-key]')].filter((e) => e.getBoundingClientRect().height > 0);
    const at = drawn.find((e) => e.getBoundingClientRect().bottom >= window.innerHeight / 2) ?? drawn.at(-1);
    return { key: at?.getAttribute('data-row-key') ?? '', top: [...document.querySelectorAll('*')].every((e) => e.scrollTop === 0) };
  });

const inSight = (page: Page, key: string): Promise<boolean> =>
  page.evaluate((k) => {
    const box = [...document.querySelectorAll('main [data-row-key]')].find((e) => e.getAttribute('data-row-key') === k)?.getBoundingClientRect();
    return box !== undefined && box.bottom > 0 && box.top < window.innerHeight;
  }, key);

/** Whether nothing of the page, its head included, is over the middle of the row. */
const uncovered = (page: Page, key: string): Promise<boolean> =>
  page.evaluate((k) => {
    const row = [...document.querySelectorAll('main [data-row-key]')].find((e) => e.getAttribute('data-row-key') === k);
    const box = row?.getBoundingClientRect();
    return row !== undefined && box !== undefined && row.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2));
  }, key);

/** Five places to start from, in the list of `rows`. */
const PLACES = ['head', 'whole', 'middle', 'last', 'end'] as const;
const goTo = (page: Page, rows: string, place: (typeof PLACES)[number]): Promise<void> =>
  page.evaluate(
    ([at, where]) => {
      const all = [...document.querySelectorAll(`main ${at}`)];
      const box = all[0]?.closest('table, ul');
      if (where === 'head') box?.scrollIntoView({ block: 'start' });
      else if (where === 'whole') box?.scrollIntoView({ block: 'center' });
      else if (where === 'middle') all[Math.floor(all.length / 2)]?.scrollIntoView({ block: 'center' });
      else if (where === 'last') all.at(-1)?.scrollIntoView({ block: 'center' });
      else for (let e = box ?? null; e !== null; e = e.parentElement) e.scrollTop = e.scrollHeight;
    },
    [rows, place] as const,
  );

for (const [scene, rows] of [
  ['extra-security-compliance', '[data-control]'],
  ['extra-security-policies-many', '[data-policy-row]'],
  ['extra-security-policies-many', '[data-resource-row]'],
  ['extra-security-many', '[data-workload-row]'],
] as const) {
  for (const [name, ways] of [
    ['upright', [UPRIGHT, ASIDE, UPRIGHT, ASIDE]],
    ['on its side', [ASIDE, UPRIGHT, ASIDE, UPRIGHT]],
  ] as const) {
    for (const place of PLACES) {
      test(`${scene} ${rows} read ${name} from its ${place}, then turned three times, keeps its row`, async ({ page }) => {
        await open(page, scene, rows);
        await turn(page, ways[0]);
        await goTo(page, rows, place);
        await page.waitForTimeout(250);
        // The row read first is the one, whatever the turns do to the page; at its top, nobody reads a row and it stays there.
        const { key, top } = await middle(page);
        const lost: string[] = [];
        for (const [i, way] of ways.slice(1).entries()) {
          await turn(page, way);
          const kept = top ? (await middle(page)).top : (await inSight(page, key)) && (await uncovered(page, key));
          if (!kept) lost.push(`turn ${String(i + 1)}: ${top ? 'the top' : key}`);
        }
        expect(lost).toEqual([]);
      });
    }
  }
}

/* The row is then in the second list of the page, under one that a turn makes shorter or longer. Not every browser
 * moves the page with what changes above (`overflow-anchor`). */
for (const anchor of ['auto', 'none']) {
  test(`a turn after a filter keeps the row that took the place of the one being read, overflow-anchor ${anchor}`, async ({ page }) => {
    for (const ways of [[UPRIGHT, ASIDE], [ASIDE, UPRIGHT]] as const) {
      await open(page, 'extra-security-many', '[data-workload-row]');
      await page.addStyleTag({ content: `* { overflow-anchor: ${anchor} !important }` });
      await turn(page, ways[0]);
      await page.locator('main [data-workload-row]').nth(30).evaluate((e) => {
        e.scrollIntoView({ block: 'center' });
      });
      await page.waitForTimeout(250);
      await page.locator('main input').first().evaluate((e) => {
        (e as HTMLElement).focus({ preventScroll: true });
      });
      const all = await page.locator('main [data-row-key]').count();
      await page.keyboard.insertText('orders');
      await expect.poll(() => page.locator('main [data-row-key]').count()).toBeLessThan(all);
      await page.waitForTimeout(250);
      const { key, top } = await middle(page);
      expect(top).toBe(false);
      await turn(page, ways[1]);
      expect(await inSight(page, key), key).toBe(true);
      expect(await uncovered(page, key), key).toBe(true);
    }
  });
}

/* A terminal under the page, or the page over its rows, may never stand still. */
for (const where of ['under the page', 'over the rows, which follow', 'over the rows, which are pushed'] as const) {
  test(`a turn keeps the row being read while something is written all the time ${where}`, async ({ page }) => {
    await open(page, 'extra-security-many', '[data-workload-row]');
    const centre = async (n: number): Promise<void> => {
      await page.locator('main [data-workload-row]').nth(n).evaluate((e) => {
        e.scrollIntoView({ block: 'center' });
      });
      await page.waitForTimeout(250);
    };
    await centre(5);
    await page.evaluate((at) => {
      const out = document.createElement('div');
      let box = document.querySelector('main [data-row-key]')?.parentElement ?? null;
      while (box !== null && box.scrollTop === 0) box = box.parentElement;
      if (at === 'under the page') {
        out.style.cssText = 'position: fixed; bottom: 0';
        document.body.append(out);
      } else {
        out.style.flexShrink = '0';
        if (box === null) throw new Error('nothing scrolls');
        box.style.overflowAnchor = at.endsWith('follow') ? 'auto' : 'none';
        box.prepend(out);
      }
      let lines = 0;
      setInterval(() => {
        lines += 1;
        out.replaceChildren(document.createElement('i'));
        if (at !== 'under the page') out.style.height = `${String(lines)}px`;
      }, 30);
    }, where);
    await centre(40);
    const { key } = await middle(page);
    await turn(page, ASIDE);
    expect(await inSight(page, key), key).toBe(true);
  });
}

/* Turned, scrolled away and back to the top: the row the turn kept is no longer read. */
for (const scene of ['extra-security-large-compliance', 'extra-security-sbom']) {
  for (const by of [60, 120]) {
    test(`${scene}, turned, scrolled ${String(by)} px and back to its top, stays there`, async ({ page }) => {
      await open(page, scene, '[data-row-key]');
      await turn(page, ASIDE);
      const scroll = async (to: number): Promise<void> => {
        await page.evaluate((top) => {
          for (let e = document.querySelector('main [data-row-key]')?.parentElement ?? null; e !== null; e = e.parentElement) if (/auto|scroll/.test(getComputedStyle(e).overflowY)) e.scrollTop = top;
        }, to);
        await page.waitForTimeout(250);
      };
      await scroll(300);
      await turn(page, UPRIGHT);
      await scroll(by);
      await scroll(0);
      for (const way of [ASIDE, UPRIGHT]) {
        await turn(page, way);
        expect((await middle(page)).top).toBe(true);
      }
    });
  }
}

/* A dialog's own rows are over the page: the one read behind it is the page's. */
test('a turn under a dialog that has rows of its own keeps the row of the page', async ({ page }) => {
  await open(page, 'extra-security-compliance', '[data-control]');
  await goTo(page, '[data-control]', 'middle');
  await page.evaluate(() => {
    const over = document.createElement('dialog');
    over.style.cssText = 'position: fixed; inset: 0; height: 100%';
    const row = document.createElement('li');
    row.setAttribute('data-row-key', 'over');
    row.style.height = '100vh';
    over.append(row);
    document.body.prepend(over);
    over.setAttribute('open', '');
  });
  await page.waitForTimeout(250);
  const key = await page.evaluate(() => [...document.querySelectorAll('main [data-row-key]')].find((e) => e.getBoundingClientRect().height > 0 && e.getBoundingClientRect().bottom >= window.innerHeight / 2)?.getAttribute('data-row-key') ?? '');
  expect(key).not.toBe('');
  await turn(page, ASIDE);
  expect(await inSight(page, key), key).toBe(true);
});

test('a figure of a row is on one line, however little room it has', async ({ page }) => {
  await open(page, 'extra-security-many', '[data-workload-row]');
  const lines = await page.locator('main [data-phone-list] [data-row-key] .tabular-nums').evaluateAll((all) =>
    all.slice(0, 40).map((e) => {
      const figure = document.createElement('span');
      figure.className = e.className;
      figure.style.cssText = 'display: inline-block; width: 1ch';
      figure.textContent = '123,456';
      e.after(figure);
      const range = document.createRange();
      range.selectNodeContents(figure);
      return new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size;
    }),
  );
  expect(lines.length).toBeGreaterThan(0);
  expect(new Set(lines)).toEqual(new Set([1]));
});
