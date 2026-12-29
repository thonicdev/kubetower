import { expect, test } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Settings › Clusters and the MCP server: every badge's detail is a tap away  */
/* -------------------------------------------------------------------------- */

// Touch without `isMobile`, as phone.spec does.
test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

for (const scene of ['settings-kubeconfig', 'settings-monitoring-server', 'settings-mcp-on']) {
  test(`at 390 a tap on each badge of ${scene} shows its detail, and no badge keeps it for a hover`, async ({ page }) => {
    await page.goto(`/?scene=${scene}`);
    await page.locator('#page h2').first().waitFor();
    await page.waitForTimeout(300);
    const hoverOnly = await page.locator('#page [data-pill][title]').evaluateAll((pills) =>
      pills.map((pill) => `${pill.textContent.trim()}: ${pill.getAttribute('title') ?? ''}`),
    );
    expect(hoverOnly, 'a badge whose detail is a hover only').toEqual([]);
    const badges = page.locator('#page [data-detail-tip]:has([data-pill]) button:visible');
    const count = await badges.count();
    console.log(`${scene}: ${String(count)} badges with a detail`);
    for (let i = 0; i < count; i += 1) {
      const badge = badges.nth(i);
      await badge.scrollIntoViewIfNeeded();
      const want = (await badge.getAttribute('title')) ?? '';
      expect(want, `badge ${String(i)} has no detail`).not.toBe('');
      await badge.tap();
      const panel = page.locator('[data-detail-tip-text]');
      await expect(panel).toHaveCount(1);
      await expect(panel).toHaveText(want);
      await badge.tap();
      await expect(panel).toHaveCount(0);
    }
  });
}

test('at 390 the MCP server keeps its two badges, and one says its proposals wait for a review', async ({ page }) => {
  await page.goto('/?scene=settings-mcp-on');
  const badges = page.locator('[data-settings="mcp"] [data-detail-tip] button:visible');
  await expect(badges).toHaveText(['read-only', 'proposals']);
  await badges.last().tap();
  await expect(page.locator('[data-detail-tip-text]')).toContainText('after your review');
});
