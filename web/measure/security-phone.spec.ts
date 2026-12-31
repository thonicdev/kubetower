import { expect, test } from '@playwright/test';
import { phoneList } from './phone-list';

/** What a workload's row does not say in the list: its components, counted on its page; the zeros of `Clean`; what a scan that was not made would count; and a signature there is none of. */
const UNSAID = '[data-component-count], tr:has([data-clean]) [data-count], tr:has([data-unscanned]) td.text-right, [data-signature=none]';
/** A policy with no severity. */
const UNRATED = 'td:nth-child(5):not(:has([data-sev]))';

/* Every table of Security Center, and of its tabs, on a phone. */
for (const scene of ['extra-security', 'extra-security-many']) {
  // A workload with no fault says so, with no zero; its components are counted on its page.
  phoneList({ scene, rows: '[data-workload-row]', apart: UNSAID });
}
for (const scene of ['extra-security-policies', 'extra-security-policies-many']) {
  phoneList({ scene, rows: '[data-policy-row]', apart: UNRATED });
  phoneList({ scene, rows: '[data-resource-row]', adds: /^policy$/ });
}
phoneList({ scene: 'extra-security-policy', rows: '[data-policy-result]', inert: true });
phoneList({ scene: 'extra-security-rbac', rows: '[data-finding]', apart: 'tr:has([data-clean]) [data-count]', inert: true });
phoneList({ scene: 'extra-security-compliance', rows: '[data-control]', inert: true });
phoneList({ scene: 'extra-security-workload', rows: '[data-container]', inert: true });
phoneList({ scene: 'extra-security-workload', rows: '[data-cve-row]', adds: /^→$/ });
phoneList({ scene: 'extra-security-sbom', rows: '[data-sbom-image]', inert: true });
phoneList({ scene: 'extra-security-sbom', rows: '[data-component]', inert: true });
for (const [tab, rows] of [
  ['policies', '[data-policy-result]'],
  ['config', '[data-check]'],
  ['secrets', '[data-secret]'],
] as const) {
  phoneList({ scene: `extra-security-${tab}-tab`, rows, inert: true });
}

/* The same with counts over 999, a score of 10.0 and long names. */
for (const [view, rows, more] of [
  ['', '[data-workload-row]', { apart: UNSAID }],
  ['-policies', '[data-policy-row]', { apart: UNRATED }],
  ['-policies', '[data-resource-row]', { adds: /^policy$/ }],
  ['-policy', '[data-policy-result]', { inert: true }],
  ['-rbac', '[data-finding]', { apart: 'tr:has([data-clean]) [data-count]', inert: true }],
  ['-compliance', '[data-control]', { inert: true }],
  ['-workload', '[data-container]', { inert: true }],
  ['-workload', '[data-cve-row]', { adds: /^→$/ }],
  ['-policies-tab', '[data-policy-result]', { inert: true }],
  ['-secrets-tab', '[data-secret]', { inert: true }],
] as const) {
  phoneList({ scene: `extra-security-large${view}`, rows, ...more });
}

/* Four counts of five figures take two lines when the text is large, and stay in their row. */
for (const [view, rows] of [['', '[data-workload-row]'], ['-rbac', '[data-finding]'], ['-workload', '[data-container]']] as const) {
  test(`the four counts of extra-security-large${view} stay inside their row with the text twice as large`, async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 900 });
    await page.goto(`/?scene=console-extra-security-large${view}&welcome=off`);
    const list = page.locator(`main li${rows}`);
    await list.first().waitFor();
    expect(await list.locator('[data-count]').count()).toBeGreaterThanOrEqual(4);
    // What the browser's own size scales, then the letters, whose sizes are in pixels.
    for (const property of ['font-size', '--text-xs']) {
      const out = await list.evaluateAll((all, name) => {
        const root = document.documentElement;
        root.style.setProperty(name, `${String(2 * parseFloat(getComputedStyle(root).getPropertyValue(name)))}px`);
        const past = all.flatMap((li) => {
          const row = li.getBoundingClientRect();
          return [...li.querySelectorAll('[data-count]')].filter((c) => c.getBoundingClientRect().left < row.left || c.getBoundingClientRect().right > row.right).map((c) => c.textContent);
        });
        root.style.removeProperty(name);
        return past;
      }, property);
      expect(out, property).toEqual([]);
    }
  });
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

/** What a menu or a dialog covers is still where the person was. */
for (const role of ['menu', 'dialog']) {
  test(`a ${role} open over the workloads while the phone is turned keeps the row under it in sight`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/?scene=console-extra-security-many&welcome=off');
    const row = page.locator('main li[data-workload-row]').nth(40);
    await row.waitFor();
    await page.waitForLoadState('networkidle');
    await row.evaluate((e, kind) => {
      e.scrollIntoView({ block: 'center' });
      const over = document.createElement('div');
      over.setAttribute('role', kind);
      over.setAttribute('style', 'position: fixed; inset: 0; z-index: 99');
      over.append(document.createElement('button'));
      document.body.append(over);
      over.querySelector('button')?.focus();
    }, role);
    const key = (await row.getAttribute('data-row-key')) ?? '';
    for (const [width, height, kind] of [[844, 390, 'tr'], [390, 844, 'li']] as const) {
      await page.waitForTimeout(300);
      await page.setViewportSize({ width, height });
      await expect(page.locator(`main ${kind}[data-workload-row][data-row-key=${JSON.stringify(key)}]`)).toBeInViewport();
    }
  });
}
