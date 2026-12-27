import { expect, test } from '@playwright/test';

/* The consumer groups and the ACLs of Kafka Explorer stay in the narrowest phones. */
for (const width of [320, 390]) {
  for (const scene of ['one', 'many', 'partial']) {
    test(`at ${String(width)} the list, ${scene}, is no wider than the page`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=extra-kafka-${scene}`);
      await page.locator('[data-kafka-card]').first().waitFor();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
    });
  }

  for (const scene of ['cluster', 'large', 'large-brokers', 'groups', 'groups-unread', 'topic-groups', 'group', 'group-members', 'acls', 'acls-cut', 'user-one', 'user-refused', 'topics-hidden', 'brokers-hidden']) {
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

/** What is wrong is said on arrival, whatever its size and however many there are. */
for (const width of [390, 820, 1280]) {
  test(`at ${String(width)} a topic that is offline or under-replicated is named without a press`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=extra-kafka-small');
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
      const [large, counted] = [await page.getByText('Kafka 3.7 is no longer supported.').count(), await page.locator('[data-warned]').evaluateAll((all) => all.filter((e) => e.getBoundingClientRect().width > 40 && /^\d+ warnings?$/.test(e.textContent)).length)];
      expect(large).toBe(6);
      expect(large + counted).toBe(await cards.count());
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
    });
  }
}
