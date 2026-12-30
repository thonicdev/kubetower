import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';
import { brokenWords, cutText } from './words';

/* The consumer groups and the ACLs of Kafka Explorer stay in the narrowest phones. */
for (const width of [320, 390]) {
  for (const scene of ['one', 'two', 'five', 'forty', 'many', 'partial']) {
    test(`at ${String(width)} the list, ${scene}, is no wider than the page`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=extra-kafka-${scene}`);
      await page.locator('[data-kafka-card]').first().waitFor();
      expect(await sideways(page)).toBe(0);
    });
  }

  for (const scene of ['cluster', 'map', 'unread', 'gone', 'large', 'large-brokers', 'groups', 'groups-unread', 'topic-groups', 'group', 'group-members', 'acls', 'acls-cut', 'user-one', 'user-refused', 'topics-hidden', 'brokers-hidden']) {
    test(`at ${String(width)} ${scene} draws nothing past the edge`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=extra-kafka-${scene}`);
      await page.locator('[data-group], [data-spot], [data-member], [data-rule], [data-topic], [data-area], [data-code], [data-broker]').first().waitFor();
      const past = await page.evaluate(() => {
        const list = document.querySelector('[data-kafka-cluster], [data-kafka-topic], [data-kafka-group]');
        if (list === null) throw new Error('no page');
        const edge = list.getBoundingClientRect().right;
        // A row of tabs scrolls by itself.
        return [...list.querySelectorAll('*')].filter((e) => e.closest('[role="tablist"]') === null && e.getBoundingClientRect().right > edge + 0.5).map((e) => `${e.tagName} ${e.textContent.slice(0, 20)}`);
      });
      expect(past).toEqual([]);
    });
  }
}

/** On a phone what is said of the cluster has the page's width under the drawing, and the counts share a line. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const [scene, lines] of [['groups', width < 375 ? 2 : 1], ['acls', width < 375 ? 2 : 1]] as const) {
    test(`at ${String(width)} in the console, the head of ${scene} is short: a line for each listener, the counts together`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-kafka-${scene}&welcome=off`);
      await page.locator('[data-list-head] button').first().waitFor();
      const drawn = await page.evaluate(() => {
        const box = (e: Element | null) => e?.getBoundingClientRect() ?? new DOMRect();
        const facts = document.querySelector('[data-cluster-facts]');
        return {
          under: box(facts).top >= box(document.querySelector('[data-kafka-cluster] header svg')).bottom - 1,
          wide: box(facts).width === box(facts?.closest('header') ?? null).width,
          listeners: [...document.querySelectorAll('[data-listener]')].map((e) => e.getClientRects().length === 1 && e.getBoundingClientRect().height < 24),
          lines: new Set([...document.querySelectorAll('[data-list-head] button')].map((e) => Math.round(e.getBoundingClientRect().top))).size,
          cut: [...document.querySelectorAll('[data-list-head] button span')].filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth > 0).map((e) => e.textContent),
        };
      });
      const { lines: taken, ...rest } = drawn;
      expect(rest).toEqual({ under: true, wide: true, listeners: [true, true, true], cut: [] });
      expect(taken).toBeLessThanOrEqual(lines);
    });
  }
}

/** What is wrong is said on arrival, whatever its size and however many there are. */
for (const width of [390, 820, 1280]) {
  test(`at ${String(width)} the topics that are not well are the first of the list, on the first screen`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kafka-small&welcome=off');
    const rows = page.locator('[data-topic]');
    await rows.first().waitFor();
    await expect(rows.first()).toContainText('gone-offline');
    await expect(rows.nth(1)).toContainText('2 under-replicated');
    const box = await rows.nth(1).boundingBox();
    expect((box?.y ?? 1e9) + (box?.height ?? 0)).toBeLessThan(900);
  });
}

for (const width of [390, 820, 1280]) {
  test(`at ${String(width)} a topic that is offline or under-replicated is named above the map`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=extra-kafka-small-map');
    const named = page.locator('[data-small-area="tiny-under"]');
    await named.waitFor();
    expect(await page.locator('[data-area="tiny-under"]').evaluate((e) => e.getBoundingClientRect().height * e.getBoundingClientRect().width)).toBeLessThan(400);
    const box = await named.boundingBox();
    const map = await page.locator('[data-treemap]').boundingBox();
    expect((box?.y ?? 1e9) + (box?.height ?? 0)).toBeLessThanOrEqual(map?.y ?? 0);
    await expect(named).toContainText('2 under-replicated');
    // The brokers give no size for an offline topic: it is under the map, the first there.
    await expect(page.locator('[data-topic-flat]').first()).toHaveText('gone-offline1 offline');
    // Every area with something wrong has its name on it or above.
    const unnamed = await page.evaluate(() =>
      [...document.querySelectorAll('[data-area]:not([data-level="ok"])')].filter((e) => e.textContent === '' && document.querySelector(`[data-small-area="${String(e.getAttribute('data-area'))}"]`) === null).map((e) => e.getAttribute('data-area')),
    );
    expect(unnamed).toEqual([]);
  });

  for (const scene of ['warned', 'warned-many']) {
    test(`at ${String(width)} every cluster with a warning says so, ${scene}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=extra-kafka-${scene}`);
      const cards = page.locator('[data-kafka-card]');
      await cards.first().waitFor();
      // Named on each, and none is cut.
      const cut = await cards.evaluateAll((all) =>
        all.filter((card) => {
          const box = card.getBoundingClientRect();
          return !card.textContent.includes('Kafka 3.7 is no longer supported.') || [...card.querySelectorAll('[data-troubles] *, [data-facts] *')].some((e) => [...e.getClientRects()].some((r) => r.right > box.right + 0.5 || r.bottom > box.bottom + 0.5));
        }).length,
      );
      expect(cut).toBe(0);
      expect(await sideways(page)).toBe(0);
    });
  }
}

/** Four tiles at least in a line from 1280 px, all of one size. */
for (const [width, columns, high] of [
  [390, 1, 520],
  [820, 3, 200],
  [1280, 4, 200],
  [1600, 5, 100],
] as const) {
  test(`at ${String(width)} five clusters take ${String(columns)} in a line`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kafka-five&welcome=off');
    const cards = page.locator('[data-kafka-card]');
    await expect(cards).toHaveCount(5);
    const boxes = await cards.evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect));
    expect(boxes.filter((b) => b.top === boxes[0]?.top)).toHaveLength(columns);
    expect(new Set(boxes.map((b) => `${b.width.toFixed(1)}x${b.height.toFixed(1)}`)).size).toBe(1);
    expect((boxes.at(-1)?.bottom ?? 0) - (boxes[0]?.top ?? 0)).toBeLessThan(high);
  });
}

/** In the console a phone of 320 px leaves a page 264: no word there is in pieces, and nothing scrolls sideways. */
for (const width of [320, 350, 360, 375, 390]) {
  for (const scene of ['kafka', 'kafka-cluster', 'kafka-warned-many', 'kafka-large-brokers', 'kafka-groups', 'kafka-group-members', 'kafka-acls', 'kafka-topic', 'kafka-map', 'kafka-config']) {
    test(`at ${String(width)} in the console, no word of ${scene} is in pieces`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
      await page.locator('main :is(h1, h2, h3, table, li, dl):visible').first().waitFor();
      await page.waitForLoadState('networkidle');
      expect(await brokenWords(page)).toEqual([]);
      expect(await cutText(page)).toEqual([]);
      expect(await sideways(page)).toBe(0);
      const past = await page.locator('main table').evaluateAll((all) => all.map((t) => (t.parentElement?.scrollWidth ?? 0) - (t.parentElement?.clientWidth ?? 0)));
      expect(past.filter((n) => n > 0)).toEqual([]);
      // Every tab is seen, on a second line where one is not enough.
      expect(await page.locator('main [role="tablist"]').evaluateAll((all) => all.map((e) => e.scrollWidth - e.clientWidth).filter((n) => n > 0))).toEqual([]);
      // Nor is a name cut to its first letters.
      const cut = await page.locator('main [data-name]').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth && e.clientWidth < 100).map((e) => e.textContent));
      expect(cut).toEqual([]);
    });
  }
}

/** The box of the ACLs is alone on its line: from the left on a phone, at the right from 640px. */
for (const [width, side] of [[320, 'left'], [390, 'left'], [1280, 'right']] as const) {
  test(`at ${String(width)} the search of the ACLs is at the ${side}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-kafka-acls&welcome=off');
    const box = page.locator('main [data-filter-box]');
    await box.waitFor();
    const away = await box.evaluate((e, edge) => Math.abs(e.getBoundingClientRect()[edge] - (e.parentElement as Element).getBoundingClientRect()[edge]), side);
    expect(away).toBeLessThan(1);
  });
}

test.describe('under a finger', () => {
  test.use({ hasTouch: true });
  for (const width of [320, 390]) {
    for (const scene of ['kafka-topics', 'kafka-groups', 'kafka-groups-unread', 'kafka-topic-groups']) {
      test(`at ${String(width)}, the sort of ${scene} is as low as the search, and each takes its own press`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
        const sort = page.locator('main [data-sort]');
        const field = page.locator('main [data-filter-box] input');
        await sort.evaluate((e) => e.scrollIntoView({ block: 'center' }));
        expect(await Promise.all([sort, field].map((one) => one.evaluate((e) => Math.round(e.getBoundingClientRect().height))))).toEqual([32, 32]);
        expect(await touchFaults(sort)).toEqual([]);
        expect(await touchFaults(field)).toEqual([]);
        expect(await touchFaults(page.locator('main [data-list-head] button'))).toEqual([]);
      });
    }
  }
});
