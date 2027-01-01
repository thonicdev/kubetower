import { expect, test, type Page } from '@playwright/test';
import { phoneList } from './phone-list';
import { touchFaults } from './touch';

test.use({ hasTouch: true });

const SCENES = ['extra-runtime', 'extra-runtime-many', 'extra-runtime-noted'];

/** What says a container runs Java is a column of the wide table, not in the list. */
for (const scene of ['extra-runtime', 'extra-runtime-many', 'extra-runtime-noted-apart']) phoneList({ scene, rows: '[data-jvm-container]', small: ':is([data-jvm-open], [data-name] a)', without: /^(java:|image|command|env)$/ });

async function openPage(page: Page, scene: string, width: number): Promise<void> {
  await page.setViewportSize({ width, height: 900 });
  await page.goto(`/?scene=console-${scene}&welcome=off`);
  await page.locator('main [data-jvm-container]').first().waitFor();
}

/** The version's tip, the copy and JVM each have their 44 px, unseen: the image's line is as low as its text, and none takes another's press. */
for (const scene of ['extra-runtime', 'extra-runtime-noted'])
  for (const width of [320, 390]) {
    test(`at ${String(width)}, each control of ${scene} has its own room in a low row`, async ({ page }) => {
      await openPage(page, scene, width);
      const tips = page.locator('main [data-phone-list] [data-detail-tip] button');
      expect(await tips.count()).toBe(scene === 'extra-runtime-noted' ? 3 : 0);
      for (const control of await page.locator('main [data-phone-list] :is([data-jvm-open], [data-image-line] [data-copy-state], [data-detail-tip] button)').all()) {
        await control.evaluate((e) => e.scrollIntoView({ block: 'center' }));
        expect(await touchFaults(control)).toEqual([]);
      }
      // A version without room beside its two controls is whole on a line of its own.
      const ends = await page.locator('main [data-phone-list] [data-image-end]').evaluateAll((all) =>
        all.map((e) => {
          const version = e.querySelector('[data-image-version]');
          return { tall: e.getBoundingClientRect().height, cut: version !== null && version.scrollWidth > version.clientWidth };
        }),
      );
      expect(ends.filter((e) => e.cut)).toEqual([]);
      expect(Math.max(...ends.map((e) => e.tall))).toBeLessThanOrEqual(width === 320 && scene === 'extra-runtime-noted' ? 48 : 24);
    });
  }

test('a press on the tip of a version opens it, and copies nothing', async ({ page }) => {
  await openPage(page, 'extra-runtime-noted', 390);
  const line = page.locator('main [data-phone-list] [data-image-line]').filter({ has: page.locator('[data-detail-tip]') }).first();
  const copy = line.locator('[data-copy-state]');
  const before = await copy.getAttribute('data-copy-state');
  await line.locator('[data-detail-tip] button').tap();
  await expect(line.locator('[data-detail-tip-text]')).toContainText('sha256:');
  expect(await copy.getAttribute('data-copy-state')).toBe(before);
});

for (const width of [320, 390]) {
  test(`at ${String(width)}, the notes of a container leave its pod the same room`, async ({ page }) => {
    await openPage(page, 'extra-runtime-noted', width);
    const rows = page.locator('main [data-phone-list] [data-jvm-container^="shop/"]');
    expect(await rows.locator('[data-jvm-notes]').allTextContents()).toEqual(['3 notes', 'note']);
    // The end of the name's line holds the risk alone.
    expect(await rows.evaluateAll((all) => all.map((e) => e.querySelector('[data-name]')?.nextElementSibling?.children.length))).toEqual([1, 1, 1]);
    // Beside the name, however many lines it takes. At 320 the widest risk may be under it, in a font as wide as its longest word.
    const beside = await page.locator('main [data-phone-list] [data-name]').evaluateAll((all) => all.map((e) => (e.nextElementSibling?.getBoundingClientRect().top ?? Infinity) < e.getBoundingClientRect().top + 10));
    if (width === 390) expect(beside).toEqual(beside.map(() => true));
    else expect(beside).toContain(true);
  });
}

/** Names as people have them: a word is whole beside the widest risk, or the risk goes under it. Only a word wider than the list itself is broken. */
for (const width of [320, 390]) {
  test(`at ${String(width)}, no usual word of a pod's name is in pieces beside its risk`, async ({ page }) => {
    await openPage(page, 'extra-runtime-noted', width);
    const names = page.locator('main [data-phone-list] [data-name] a');
    for (const word of ['processing', 'kubernetes', 'notification', 'authentication', 'recommendation', 'synchronization']) {
      const broken = await names.evaluateAll((all, name) =>
        all.flatMap((e) => {
          e.textContent = `${name}-7c9f4d8b6-x2kqz`;
          const range = document.createRange();
          range.setStart(e.firstChild as Text, 0);
          range.setEnd(e.firstChild as Text, name.length);
          return new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size > 1 ? [name] : [];
        }), word);
      expect(broken).toEqual([]);
    }
    await names.evaluateAll((all) => all.forEach((e) => (e.textContent = 'w'.repeat(63))));
    const past = await page.locator('main [data-phone-list]').evaluateAll((lists) => lists.filter((l) => [...l.querySelectorAll('[data-name], [data-name] + span')].some((e) => e.getBoundingClientRect().right > l.getBoundingClientRect().right + 1)).length);
    expect(past).toBe(0);
  });
}

for (const scene of SCENES)
  for (const width of [320, 390]) {
    for (const larger of ['every size', 'the letters'])
    test(`at ${String(width)} with ${larger} twice as large, ${scene} cuts nothing of its list`, async ({ page }) => {
      await openPage(page, scene, width);
      // The browser's own size scales the room; the letters have theirs in pixels.
      await page.evaluate((all) => {
        const root = document.documentElement;
        for (const name of all ? ['font-size'] : ['--text-2xs', '--text-xs', '--text-sm', '--text-base', '--text-lg', '--text-xl'])
          root.style.setProperty(name, `${String(2 * parseFloat(getComputedStyle(root).getPropertyValue(name)))}px`);
      }, larger === 'every size');
      const cut = await page.locator('main section[data-jvm-group]').evaluateAll((groups) =>
        groups.flatMap((group) => {
          const edge = group.getBoundingClientRect();
          // An image is cut in its middle, on purpose, and whole in its copy.
          const drawn = [...group.querySelectorAll('*')].filter((e) => e.closest('.sr-only, [data-image-repository], [data-jvm-bar] > :first-child') === null && e.checkVisibility());
          return drawn
            .filter((e) => {
              const at = e.getBoundingClientRect();
              return at.right > edge.right + 1 || at.left < edge.left - 1 || (e.matches('[data-pill], [data-image-version]') && (e.scrollWidth > e.clientWidth || e.scrollHeight > e.clientHeight));
            })
            .map((e) => (e.textContent ?? '').slice(0, 40));
        }),
      );
      expect(cut).toEqual([]);
      // No name is broken every two letters: its line has room for seven.
      const names = await page.locator('main [data-phone-list] [data-name]').evaluateAll((all) => all.map((e) => e.getBoundingClientRect().width / parseFloat(getComputedStyle(e).fontSize)));
      expect(Math.min(...names)).toBeGreaterThan(3.5);
      for (const control of (await page.locator('main [data-phone-list] :is([data-jvm-open], [data-copy-state], [data-detail-tip] button)').all()).slice(0, 9)) {
        await control.evaluate((e) => e.scrollIntoView({ block: 'center' }));
        expect(await touchFaults(control)).toEqual([]);
      }
    });
  }

for (const scene of SCENES) {
  test(`${scene} gives each group the same worst risk in the list as in the table`, async ({ page }) => {
    const worst = (): Promise<string[]> =>
      page.locator('main [data-jvm-group]').evaluateAll((all) => all.map((e) => `${e.getAttribute('data-jvm-group') ?? ''}: ${e.querySelector(':is(h2, th) [data-pill]')?.textContent ?? ''}`));
    await openPage(page, scene, 1280);
    const table = await worst();
    expect(new Set(table.map((g) => g.split(': ')[1])).size).toBeGreaterThan(1);
    await openPage(page, scene, 390);
    await expect(page.locator('main [data-phone-list]').first()).toBeVisible();
    expect(await worst()).toEqual(table);
  });
}

test('JVM opens the tab of the pod of its own row, and says so', async ({ page }) => {
  await openPage(page, 'extra-runtime', 390);
  const rows = page.locator('main [data-phone-list] [data-jvm-container]');
  for (const at of [0, 4, 5]) {
    const pod = ((await rows.nth(at).getAttribute('data-jvm-container')) ?? '').split('/').slice(0, 2).join('/');
    const jvm = rows.nth(at).locator('[data-jvm-open]');
    await jvm.tap();
    await expect(page.locator('[data-jvm-panel]')).toHaveAttribute('data-jvm-panel', pod);
    await expect(jvm).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('[data-jvm-open][aria-pressed="true"]')).toHaveCount(1);
    await page.locator('[data-jvm-panel-close]').tap();
    await expect(jvm).toHaveAttribute('aria-pressed', 'false');
  }
});

test('a workload in two namespaces has a name of its own in each', async ({ page }) => {
  await openPage(page, 'extra-runtime-noted', 390);
  await page.getByRole('button', { name: 'Workload', exact: true }).tap();
  await expect(page.getByRole('region', { name: 'Deployment order-processing, shop', exact: true })).toHaveCount(1);
  await expect(page.getByRole('list', { name: 'Java containers of Deployment order-processing, staging', exact: true })).toHaveCount(1);
});
