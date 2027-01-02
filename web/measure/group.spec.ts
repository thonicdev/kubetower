import { expect, test } from '@playwright/test';

/** The page of a heading: nothing goes sideways, no tile's words are cut, and a
 *  refused kind has no figure. */
for (const [scene, refused] of [
  ['group-workloads', 'StatefulSets'],
  ['group-network', undefined],
  ['group-configuration', 'Secrets'],
  ['group-access-control', undefined],
  ['group-storage', undefined],
  ['group-custom', undefined],
  ['group-favourites', 'Secrets'],
  ['group-extra', undefined],
  ['group-custom-long', undefined],
  ['group-storage-long', undefined],
] as const)
for (const width of scene.endsWith('-long') ? [1280, 350, 320] : [1280, 820, 390, 320]) {
  test(`${scene} holds in its column at ${String(width)}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript(() => {
      if (window.innerWidth < 700) localStorage.setItem('kubetower.menu.mode', 'hidden');
    });
    await page.goto(`/?scene=${scene}`);
    await page.waitForSelector(scene === 'group-favourites' ? '[data-kind-tile]' : scene === 'group-extra' ? '[data-extra-tile][data-level]' : '[data-group-page] table');
    const reading = await page.evaluate(() => {
      const main = document.querySelector('main');
      return {
        sideways: main === null ? -1 : main.scrollWidth - main.clientWidth,
        cut: [...document.querySelectorAll<HTMLElement>('[data-kind-tile] *, [data-extra-tile] *')]
          // A word for a screen reader alone is a pixel wide.
          .filter((one) => !one.classList.contains('sr-only'))
          // The words an emblem draws are part of its picture.
          .filter((one) => one.closest('svg[data-emblem]') === null)
          .filter((one) => one.scrollWidth > one.clientWidth + 1 && getComputedStyle(one).display !== 'inline')
          .map((one) => one.textContent),
      };
    });
    expect(reading).toEqual({ sideways: 0, cut: [] });
    // What is wrong is read whole on a phone, where nothing can be hovered.
    if (width < 700) {
      const cutWhy = await page.locator('[data-group-page] tbody [data-why]').evaluateAll((all) => all.filter((one) => one.scrollWidth > one.clientWidth).length);
      expect(cutWhy).toBe(0);
      // The kind after a name is there whole, or not at all.
      const halfKind = await page.locator('[data-group-page] tbody [data-kind-word]').evaluateAll((all) =>
        all.filter((one) => {
          const [word, line] = [one.getBoundingClientRect(), one.parentElement?.getBoundingClientRect()];
          if (line === undefined) return true;
          // A word that had no room went to the next line, which is not drawn.
          if (word.top >= line.bottom - 1) return false;
          return word.right > line.right + 1 || word.bottom > line.bottom + 1;
        }).length,
      );
      expect(halfKind).toBe(0);
    }
    // A definition's name says which it is by its end.
    if (width < 700 && scene.startsWith('group-custom')) {
      const names = page.locator('[data-group-page] tbody [title^="CustomResourceDefinition "]');
      const past = await names.evaluateAll((all) =>
        all.map((one) => {
          // The letters and not the box: a name that does not break is drawn past it.
          const text = document.createRange();
          text.selectNodeContents(one);
          const date = one.closest('tr')?.lastElementChild?.getBoundingClientRect().left ?? 0;
          return [one.scrollWidth - one.clientWidth, Math.max(0, Math.round(text.getBoundingClientRect().right - date))];
        }),
      );
      expect(past).toEqual([[0, 0], [0, 0]]);
    }
    // Where the kind has a column of its own, it is read whole there.
    const cutKind = await page.locator('[data-group-page] tbody [data-kind-column]').evaluateAll((all) =>
      all.filter((one) => one.scrollWidth > one.clientWidth).map((one) => one.textContent),
    );
    expect(cutKind).toEqual([]);
    if (refused !== undefined) await expect(page.locator(`[data-kind-tile="${refused.toLowerCase()}"]`)).toHaveText(`${refused}Refused`);
  });
}

test('a name with no place to break stays out of the figure beside it', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await page.addInitScript(() => {
    localStorage.setItem('kubetower.menu.mode', 'hidden');
  });
  await page.goto('/?scene=group-favourites');
  const past = await page.locator('[data-kind-tile="pods"] a').evaluate((one) => {
    one.textContent = 'kafkamirrormakerconnectors';
    const text = document.createRange();
    text.selectNodeContents(one);
    return text.getBoundingClientRect().right - (one.nextElementSibling?.getBoundingClientRect().left ?? 0);
  });
  expect(past).toBeLessThanOrEqual(0);
});

test('a kind whose name has no room beside its figure goes on a line of its own, word by word', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await page.addInitScript(() => {
    localStorage.setItem('kubetower.menu.mode', 'hidden');
  });
  await page.goto('/?scene=group-configuration');
  const name = page.locator('[data-kind-tile="horizontalpodautoscalers"] a');
  await name.waitFor();
  const lines = await name.evaluate((one) => {
    const figure = one.nextElementSibling;
    if (figure !== null) figure.textContent = '≥ 1,234,567';
    const out: string[] = [];
    let top = Number.NEGATIVE_INFINITY;
    const walk = document.createTreeWalker(one, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node !== null; node = walk.nextNode()) {
      for (const [i, letter] of [...(node.nodeValue ?? '')].entries()) {
        const range = document.createRange();
        range.setStart(node, i);
        range.setEnd(node, i + 1);
        const at = range.getBoundingClientRect().top;
        if (at > top + 1) out.push('');
        top = Math.max(top, at);
        out.push(`${out.pop() ?? ''}${letter}`);
      }
    }
    return out;
  });
  expect(lines.length).toBeGreaterThan(1);
  expect(lines.join('')).toBe('HorizontalPodAutoscalers');
  expect(lines.filter((line) => !/^[A-Z]/.test(line))).toEqual([]);
});

/** The menu's headings: the name opens the page, the chevron folds, and both can
 *  be touched on a phone. */
test('a heading with a page has two controls, each a finger wide', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true });
  const page = await context.newPage();
  await page.addInitScript(() => {
    localStorage.setItem('kubetower.menu.mode', 'shown');
  });
  await page.goto('/?scene=group-workloads');
  await page.waitForSelector('[data-group-page] table');
  if (!(await page.locator('#menu').isVisible())) await page.keyboard.press('Control+b');
  const head = page.locator('#menu [data-group="workloads"]');
  const boxes = await Promise.all(['[data-group-toggle]', '[data-group-link]'].map((one) => head.locator(one).boundingBox()));
  for (const box of boxes) {
    expect(box?.height).toBeGreaterThanOrEqual(40);
    expect(box?.width).toBeGreaterThanOrEqual(36);
  }
  await expect(head.locator('[data-kind="pods"]')).toBeVisible();
  await head.locator('[data-group-toggle]').click();
  await expect(head.locator('[data-kind="pods"]')).toBeHidden();
  await context.close();
});
