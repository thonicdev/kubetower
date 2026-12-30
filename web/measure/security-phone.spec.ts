import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';

/* Every table of Security Center, and of its tabs, on a phone. */
for (const scene of ['extra-security', 'extra-security-many']) {
  // A workload with no fault says so, with no zero; its components are counted on its page.
  phoneList({ scene, rows: '[data-workload-row]', apart: '[data-component-count], tr:has([data-clean]) [data-count]' });
}
for (const scene of ['extra-security-policies', 'extra-security-policies-many']) {
  phoneList({ scene, rows: '[data-policy-row]' });
  phoneList({ scene, rows: '[data-resource-row]', lost: scene === 'extra-security-policies' });
}
phoneList({ scene: 'extra-security-policy', rows: '[data-policy-result]', inert: true });
phoneList({ scene: 'extra-security-rbac', rows: '[data-finding]', apart: 'tr:has([data-clean]) [data-count]', inert: true });
phoneList({ scene: 'extra-security-compliance', rows: '[data-control]', inert: true });
phoneList({ scene: 'extra-security-workload', rows: '[data-container]', inert: true });
phoneList({ scene: 'extra-security-workload', rows: '[data-cve-row]' });
phoneList({ scene: 'extra-security-sbom', rows: '[data-sbom-image]', inert: true });
phoneList({ scene: 'extra-security-sbom', rows: '[data-component]', inert: true });
for (const [tab, rows] of [
  ['policies', '[data-policy-result]'],
  ['config', '[data-check]'],
  ['secrets', '[data-secret]'],
] as const) {
  phoneList({ scene: `extra-security-${tab}-tab`, rows, inert: true });
}

/** An ellipsis would say that the name goes on; here it is the head of what is read. */
for (const width of [320, 390]) {
  test(`at ${String(width)} the name of a policy is read whole over its results`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/?scene=console-extra-security-policy&welcome=off');
    const head = page.locator('main [data-policy-detail] [data-page-header]');
    await head.waitFor();
    expect(await head.locator('h2, [data-header-kind]').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))).toEqual([]);
  });
}
