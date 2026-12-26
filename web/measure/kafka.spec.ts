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
