import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';
import { cutText } from './words';

/** The line under a release's status says that something still runs: on a phone too it is whole, and lies over nothing. */
for (const width of [320, 390, 1280]) {
  test(`at ${String(width)}, a release says its status and the line under it whole`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-helm-list&welcome=off');
    const rows = page.locator('#panel tbody tr[data-rowid]');
    await expect(rows).toHaveCount(4);
    for (const [name, status, line] of [
      ['shop/storefront', 'failed', 'Running: revision 40 is the one Helm marks deployed'],
      ['payments/sh.helm.release.v1.ledger.v7', 'could not be read', 'un-base64ing the release: illegal base64 data at input byte 4'],
    ] as const) {
      const row = page.locator(`#panel tbody tr[data-rowid="${name}"]`);
      const read = await row.evaluate((tr, words) => {
        const texts: { text: string; box: DOMRect }[] = [];
        const walk = document.createTreeWalker(tr, NodeFilter.SHOW_TEXT);
        while (walk.nextNode()) {
          const range = document.createRange();
          range.selectNodeContents(walk.currentNode);
          const box = range.getBoundingClientRect();
          // What the values' two lines have no room for is not seen.
          const rest = walk.currentNode.parentElement?.closest('[data-phone-rest]')?.getBoundingClientRect();
          if (rest !== undefined && box.top >= rest.bottom - 1) continue;
          if (box.width > 0) texts.push({ text: walk.currentNode.textContent ?? '', box });
        }
        const edge = tr.getBoundingClientRect();
        return words.map((word) => {
          const own = texts.filter((one) => one.text === word);
          const box = own[0]?.box;
          if (own.length !== 1 || box === undefined) return `${word}: drawn ${String(own.length)} times`;
          const pill = tr.querySelector('[data-phone-line] [data-pill]')?.getBoundingClientRect();
          const out = box.top < edge.top || box.bottom > edge.bottom || box.right > edge.right;
          const over = texts.filter((one) => one.text !== word && one.box.left < box.right && one.box.right > box.left && one.box.top < box.bottom - 1 && one.box.bottom > box.top + 1);
          const pressed = pill !== undefined && texts.some((one) => one.box.bottom > pill.top + 1 && one.box.top < pill.top - 1);
          return out ? `${word}: past its row` : over.length > 0 ? `${word}: over ${over.map((one) => one.text).join()}` : pressed ? `${word}: its pill touches the line above` : 'whole';
        });
      }, [status, line]);
      expect(read, name).toEqual(['whole', 'whole']);
      // On a phone the line is under the values, not between them and the name.
      if (width < 640) {
        const under = await row.evaluate((tr) => (tr.querySelector('[data-phone-line]')?.getBoundingClientRect().top ?? 0) - (tr.querySelector('[data-phone-rest]')?.getBoundingClientRect().bottom ?? Infinity));
        expect(under, name).toBeGreaterThanOrEqual(0);
      }
    }
    expect(await cutText(page)).toEqual([]);
    expect(await sideways(page)).toBe(0);
    // A release that is well is a row as tall as any list's.
    const well = await page.locator('#panel tbody tr[data-rowid="shop/catalog"]').evaluate((tr) => [tr.getBoundingClientRect().height, tr.querySelectorAll('[data-phone-line]').length]);
    if (width < 640) expect(well).toEqual([87, 0]);
  });
}

/** The list's scroller, what it holds and what happens in it over most of a second with nobody touching it. */
const idle = (page: Page) =>
  page.evaluate(async () => {
    const panel = document.getElementById('panel') as HTMLElement;
    let changes = 0;
    const watch = new MutationObserver((list) => (changes += list.length));
    watch.observe(panel, { childList: true, subtree: true, attributes: true });
    const tops = new Set<number>();
    const until = performance.now() + 800;
    while (performance.now() < until) {
      await new Promise((done) => requestAnimationFrame(done));
      tops.add(Math.round(panel.scrollTop));
    }
    watch.disconnect();
    return { places: tops.size, still: changes < 20 };
  });

const toTheEnd = async (page: Page, last: string) => {
  await expect(async () => {
    await page.evaluate(() => {
      const panel = document.getElementById('panel') as HTMLElement;
      panel.scrollTop = panel.scrollHeight;
    });
    await expect(page.locator(`#panel tr[data-rowid="${last}"]`)).toBeInViewport({ timeout: 200 });
  }).toPass({ timeout: 10_000 });
};

/** A list whose rows are not all one height comes to rest, whatever row is at the edge of the drawn ones. */
for (const [scene, count, kept] of [
  ['console-helm-one-note', 150, 100],
  ['console-helm-notes-150', 150, 100],
  ['console-helm-notes-500', 500, 100],
  ['console-helm-notes-80', 80, 65],
] as const) {
  test(`${scene}: searched from its end, the list comes to rest`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/?scene=${scene}&welcome=off`);
    await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
    await toTheEnd(page, `payments/app-${String(count - 1).padStart(4, '0')}`);
    const search = page.locator('input[name="search"]');
    const said = page.locator('header p[aria-live]');
    await search.fill('shop');
    await expect(said).toHaveText(`${String(kept)} of ${String(count)} listed`);
    expect(await idle(page)).toEqual({ places: 1, still: true });
    await search.fill('');
    await expect(said).toHaveText(`${String(count)} listed`);
    expect(await idle(page)).toEqual({ places: 1, still: true });
  });
}

/** A row entering or leaving the drawn ones does not move those in view. */
for (const width of [320, 390]) {
  for (const scene of ['console-helm-some-notes', 'console-helm-notes-150']) {
    test(`at ${String(width)}, ${scene} scrolls by what it is asked, down and up`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=${scene}&welcome=off`);
      await page.locator('#panel tbody tr[data-rowid]').first().waitFor();
      const jumps = (by: number) =>
        page.evaluate(async (step) => {
          const panel = document.getElementById('panel') as HTMLElement;
          const frame = () => new Promise((done) => requestAnimationFrame(done));
          const out: string[] = [];
          for (let turn = 0; turn < 60; turn += 1) {
            const middle = panel.getBoundingClientRect().top + panel.clientHeight / 2;
            const row = [...panel.querySelectorAll('tr[data-rowid]')].find((tr) => tr.getBoundingClientRect().bottom > middle);
            if (row === undefined) return [...out, `turn ${String(turn)}: nothing in the middle`];
            const before = row.getBoundingClientRect().top;
            const room = step > 0 ? panel.scrollHeight - panel.clientHeight - panel.scrollTop : panel.scrollTop;
            if (room < 400) break;
            panel.scrollTop += step;
            for (let n = 0; n < 4; n += 1) await frame();
            const moved = before - row.getBoundingClientRect().top;
            if (Math.abs(moved - step) > 2) out.push(`turn ${String(turn)}: ${String(Math.round(moved))}`);
          }
          return out;
        }, by);
      expect(await jumps(150), 'down').toEqual([]);
      await toTheEnd(page, scene === 'console-helm-some-notes' ? 'payments/app-0299' : 'payments/app-0149');
      expect(await jumps(-150), 'up from the end').toEqual([]);
    });
  }
}

/** With the name and the status alone, a line takes the place of the values: no empty room is left above it. */
test('at 390, a row with nothing but its line has no empty room', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?scene=console-helm-two-columns&welcome=off');
  const row = page.locator('#panel tbody tr[data-rowid="shop/storefront"]');
  await row.waitFor();
  expect(await row.locator('[data-phone-rest]').count()).toBe(0);
  // Right under the name, however many lines the note takes: the two lines of values are 46px.
  const above = await row.evaluate((tr) => (tr.querySelector('[data-phone-line]') as Element).getBoundingClientRect().top - tr.getBoundingClientRect().top);
  expect(above).toBeGreaterThan(20);
  expect(above).toBeLessThan(60);
  await expect(page.locator('#panel tbody tr[data-rowid="shop/catalog"] [data-phone-rest]')).toContainText('deployed');
});
