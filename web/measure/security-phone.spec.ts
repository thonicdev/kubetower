import { expect, test, type Page } from '@playwright/test';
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
  ['-sbom', '[data-component]', { inert: true }],
  ['-policies-tab', '[data-policy-result]', { inert: true }],
  ['-secrets-tab', '[data-secret]', { inert: true }],
] as const) {
  phoneList({ scene: `extra-security-large${view}`, rows, ...more });
}

/** The text of each `part` of each row, in the order they are read. */
const said = (page: Page, rows: string, part: string): Promise<string[][]> =>
  page.locator(`main ${rows}`).evaluateAll((all, at) => all.map((row) => [...row.querySelectorAll(at)].map((e) => e.textContent)), part);

/* Two values that change places are the same words: the list keeps the order of the table. */
test('the list of vulnerabilities says the installed version, then the one that fixes it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-security-workload&welcome=off');
  await page.locator('main tr[data-cve-row]').first().waitFor();
  const table = await said(page, 'tr[data-cve-row]', 'td:nth-child(5), td:nth-child(6)');
  expect(new Set(table.map(([installed, fixed]) => installed === fixed))).toEqual(new Set([false]));
  await page.setViewportSize({ width: 390, height: 900 });
  await page.locator('main li[data-cve-row]').first().waitFor();
  const list = await page.locator('main li[data-cve-row]').evaluateAll((all) => all.map((row) => [...row.querySelectorAll('span')].map((e) => e.textContent).find((t) => / → /.test(t) && !t.includes('CVE-'))?.split(' → ')));
  expect(list).toEqual(table);
});
for (const rows of ['[data-policy-row]', '[data-resource-row]']) {
  test(`${rows} says what failed, then the errors, then the warnings, in the table and in the list`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/?scene=console-extra-security-large-policies&welcome=off');
    for (const [width, kind] of [[1280, 'tr'], [390, 'li']] as const) {
      await page.setViewportSize({ width, height: 900 });
      const counts = page.locator(`main ${kind}${rows}`).first().locator('.tabular-nums[title*="fail"]').last();
      await expect(counts.locator('> span')).toHaveText(['1,234', '1,042', '12,345']);
    }
  });
}
test('a resource with one policy says policy, and with more, policies', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto('/?scene=console-extra-security-policies&welcome=off');
  await page.locator('main li[data-resource-row]').first().waitFor();
  const all = (await page.locator('main li[data-resource-row]').allInnerTexts()).map((t) => /([\d,]+) (policy|policies)\b/.exec(t)?.slice(1));
  expect(all.map((x) => x?.[1])).toEqual(all.map((x) => (x?.[0] === '1' ? 'policy' : 'policies')));
  expect(new Set(all.map((x) => x?.[1])).size).toBe(2);
});

/* On a computer, the namespaces people have are on one line, beside a long one that is not. */
test('at 1280 the usual namespaces of the results of a policy are on one line', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/?scene=console-extra-security-large-policy&welcome=off');
  const cells = page.locator('main tr[data-policy-result] td:nth-child(4) > span');
  await cells.first().waitFor();
  const lines = await cells.evaluateAll((all) =>
    all.map((e) => {
      const range = document.createRange();
      range.selectNodeContents(e);
      return [e.textContent, new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size > 1] as const;
    }),
  );
  expect(lines.filter(([, broken]) => broken).map(([name]) => name)).toEqual(['kube-prometheus-stack-prometheus-node-exporter']);
  expect(lines.map(([name]) => name)).toEqual(expect.arrayContaining(['gatekeeper-system', 'external-secrets-operator']));
});

/* Scrolled a little, then back to its top: nobody reads a row there, and a turn leaves it. */
for (const scene of ['extra-security-large-compliance', 'extra-security-sbom']) {
  test(`${scene}, back at the top of its page, stays there when the phone is turned`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/?scene=console-${scene}&welcome=off`);
    const row = page.locator('main li[data-row-key]').first();
    await row.waitFor();
    await page.waitForLoadState('networkidle');
    const scroll = (top: number): Promise<number> =>
      row.evaluate((e, to) => {
        let box = e.parentElement;
        while (box !== null && !(/auto|scroll/.test(getComputedStyle(box).overflowY) && box.scrollHeight > box.clientHeight)) box = box.parentElement;
        if (box === null) throw new Error('the page does not scroll');
        box.scrollTop = to;
        return box.scrollTop;
      }, top);
    expect(await scroll(40)).toBe(40);
    await page.waitForTimeout(300);
    await scroll(0);
    await page.waitForTimeout(300);
    for (const [width, height, kind] of [[844, 390, 'tr'], [390, 844, 'li']] as const) {
      await page.setViewportSize({ width, height });
      await page.locator(`main ${kind}[data-row-key]`).first().waitFor();
      await page.waitForTimeout(300);
      expect(await page.evaluate(() => [...document.querySelectorAll('*')].filter((e) => e.scrollTop > 0).map((e) => e.scrollTop))).toEqual([]);
    }
  });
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
