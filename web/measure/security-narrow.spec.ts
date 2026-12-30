import { expect, test } from '@playwright/test';
import { sideways } from './sideways';

/* Security Center on a phone: no page scrolls sideways, the lists in its cards keep
 * their names whole and their counts in sight, and a workload's name is read whole over its buttons. */
const PAGES = [
  { scene: 'security', ready: '[data-namespaces] button', lists: ['[data-namespaces]', '[data-images]'] },
  { scene: 'security-rbac', ready: '[data-finding]', lists: [] },
  { scene: 'security-policies', ready: '[data-policy-namespaces] button', lists: ['[data-policy-namespaces]'] },
  { scene: 'security-compliance', ready: '[role="tabpanel"]', lists: [] },
  { scene: 'security-workload', ready: '[data-cve-row]', lists: [] },
  { scene: 'security-sbom', ready: '[data-licenses] button', lists: ['[data-licenses]'] },
] as const;

test.use({ hasTouch: true });

for (const width of [320, 360, 390]) {
  for (const { scene, ready, lists } of PAGES) {
    test(`at ${String(width)}, ${scene} keeps within the screen`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.goto(`/?scene=console-extra-${scene}&welcome=off`);
      await expect(page.locator(ready).first()).toBeVisible();
      expect(await sideways(page)).toBe(0);
      for (const list of lists) {
        const rows = await page.locator(`${list} button`).evaluateAll((all) =>
          all.map((row) => {
            const edge = row.closest('ul')!.getBoundingClientRect().right;
            const [name, ...rest] = [...row.children];
            return { past: [...row.children].filter((e) => e.getBoundingClientRect().right > edge + 1).length, under: rest.every((e) => e.getBoundingClientRect().top >= name!.getBoundingClientRect().bottom - 1), name: name!.getBoundingClientRect().width, cut: name!.scrollWidth - name!.clientWidth };
          }),
        );
        expect(rows.length).toBeGreaterThan(0);
        for (const row of rows) {
          expect(row.past).toBe(0);
          expect(row.under).toBe(true);
          expect(row.name).toBeGreaterThan(150);
          expect(row.cut).toBe(0);
        }
      }
    });
  }

  test(`at ${String(width)}, a workload's name is read whole over its buttons`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-extra-security-workload&welcome=off');
    const head = page.locator('main [data-page-header]');
    const name = await head.getByRole('heading', { level: 1 }).boundingBox();
    const button = await head.getByRole('button', { name: 'Refresh' }).boundingBox();
    expect(name?.width ?? 0).toBeGreaterThan(100);
    expect(button?.y ?? 0).toBeGreaterThanOrEqual((name?.y ?? 0) + (name?.height ?? 0));
    for (const level of await page.locator('[data-sev-filter]').all()) {
      const box = await level.boundingBox();
      expect((box?.x ?? width) + (box?.width ?? 1)).toBeLessThanOrEqual(width);
    }
  });
}
