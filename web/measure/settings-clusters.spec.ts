import { expect, test, type Page } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* -------------------------------------------------------------------------- */
/* Settings › Clusters                                                        */
/* -------------------------------------------------------------------------- */

const LIST = '[data-kubeconfig]';

/** What of the list is cut, outside its card, or scrolls on its own. */
async function cut(page: Page): Promise<string[]> {
  return page.evaluate((list) => {
    const card = document.querySelector<HTMLElement>(list);
    if (card === null) return ['no list'];
    const edge = card.getBoundingClientRect().right;
    const out: string[] = edge > document.documentElement.clientWidth ? ['the card is wider than the screen'] : [];
    for (const el of card.querySelectorAll<HTMLElement>('*')) {
      const box = el.getBoundingClientRect();
      if (box.width === 0 || el.closest('.sr-only') !== null) continue;
      if (box.right > edge + 0.5) out.push(`outside: ${el.tagName} ${el.textContent.slice(0, 40)}`);
      const look = getComputedStyle(el);
      if (el.tagName !== 'INPUT' && look.overflowX !== 'visible' && el.scrollWidth > el.clientWidth + 1) out.push(`cut: ${el.tagName} ${el.textContent.slice(0, 40)}`);
      if (['auto', 'scroll'].includes(look.overflowY) && el.scrollHeight > el.clientHeight + 1) out.push(`scrolls: ${el.tagName}`);
    }
    // In the list, a row's words end before its gear and its switch.
    for (const row of card.querySelectorAll('li > :first-child')) {
      const [words, ...rest] = [...row.children].filter((el) => !el.classList.contains('sr-only')).map((el) => el.getBoundingClientRect());
      const first = Math.min(...rest.filter((box) => box.width > 0).map((box) => box.left));
      for (const el of row.children[0]?.querySelectorAll('*') ?? []) {
        if (words !== undefined && el.getBoundingClientRect().right > Math.min(first, words.right) + 0.5) out.push(`under the gear: ${el.textContent.slice(0, 40)}`);
      }
    }
    return out;
  }, LIST);
}

for (const width of [320, 390, 820, 1024, 1280]) {
  test(`at ${String(width)}, nothing of the list is cut and no part of it scrolls, long or in a cluster`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const scene of ['settings-kubeconfig', 'settings-kubeconfig-12', 'settings-monitoring-prometheus', 'settings-monitoring-none', 'settings-monitoring-server']) {
      await page.goto(`/?scene=${scene}`);
      await page.locator(`${LIST} [data-context]`).first().waitFor();
      expect(await cut(page), scene).toEqual([]);
      expect(await sideways(page), scene).toBe(0);
    }
  });
}

for (const width of [320, 390, 1280]) {
  test(`at ${String(width)}, clusters that could not be read are said whole`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const scene of ['settings-clusters-unread', 'settings-clusters-unread-shared']) {
      await page.goto(`/?scene=${scene}`);
      await page.locator('[data-unread="clusters"]').waitFor();
      expect(await cut(page), scene).toEqual([]);
      expect(await sideways(page), scene).toBe(0);
    }
  });
}

/** Under the row of a file that does not read: its path, then the line and the reason, both whole (#1094). */
for (const width of [320, 390, 820, 1023, 1024, 1280]) {
  test(`at ${String(width)}, a broken kubeconfig beside a good one says its path and why, whole`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    for (const [scene, file, reason] of [
      ['settings-kubeconfig', '/home/user/.kube/broken.yaml', 'Line 12: did not find expected key'],
      [
        'settings-kubeconfig-broken',
        '/home/user/projects/infrastructure/environments/production-eu-west-1/generated/kubeconfig-production-eu-west-1-administrators.yaml',
        'Line 128: mapping values are not allowed in this context',
      ],
    ] as const) {
      await page.goto(`/?scene=${scene}`);
      await page.locator(`${LIST} [data-context="prod-eu-west"]`).waitFor();
      const why = page.locator('[data-why-unreadable]');
      await expect(why).toHaveCount(1);
      expect(await why.locator('p').allTextContents(), scene).toEqual([file, reason]);
      const row = await page.locator('[data-unreadable]').boundingBox();
      // Every letter, by the boxes of the text itself, is inside the card.
      const letters = await why.evaluate((e) => {
        const range = document.createRange();
        range.selectNodeContents(e);
        const card = e.closest('[data-kubeconfig]')?.getBoundingClientRect();
        const boxes = [...range.getClientRects()];
        return { top: Math.min(...boxes.map((b) => b.top)), past: boxes.filter((b) => card === undefined || b.left < card.left || b.right > card.right + 0.5).length };
      });
      expect(letters.past, scene).toBe(0);
      // Under the row of the table, within that of the list.
      if (width >= 1024 && row !== null) expect(letters.top, scene).toBeGreaterThanOrEqual(row.y + row.height - 1);
      expect(await cut(page), scene).toEqual([]);
      expect(await sideways(page), scene).toBe(0);
    }
  });
}

test.describe('under a finger', () => {
  test.use({ hasTouch: true, viewport: { width: 320, height: 844 } });

  test('every control of the list and of its window is 44 px at least', async ({ page }) => {
    // What a press 21 px from the middle of each control reaches: the control
    // itself or its label, whatever size it is drawn. A pixel inside 44 on each
    // side: what a point hits is settled on whole pixels.
    const small = (within: string): Promise<string[]> =>
      page.evaluate((root) => {
        const out: string[] = [];
        for (const el of document.querySelectorAll<HTMLElement>(`${root} :is(button, input, a)`)) {
          // A badge whose detail is a tap away: its size is DetailTip's.
          if (el.closest('[data-detail-tip]') !== null) continue;
          el.scrollIntoView({ block: 'center' });
          const box = el.getBoundingClientRect();
          const [x, y] = [box.left + box.width / 2, box.top + box.height / 2];
          for (const [dx, dy] of [[0, 0], [-21, 0], [21, 0], [0, -21], [0, 21]] as const) {
            const hit = document.elementFromPoint(x + dx, y + dy);
            if (hit === null || !(el.contains(hit) || hit.closest('label')?.control === el)) {
              out.push(`${el.getAttribute('aria-label') ?? (el.textContent || el.id)}: not at ${String(dx)},${String(dy)}`);
            }
          }
        }
        return out;
      }, within);
    await page.goto('/?scene=settings-kubeconfig-12');
    await page.locator('[data-cluster-edit]').first().waitFor();
    expect(await small(LIST)).toEqual([]);
    await page.goto('/?scene=settings-clusters-unread-shared');
    await page.locator('[data-unread="clusters"]').waitFor();
    expect(await small(LIST)).toEqual([]);
    expect(Math.round((await page.getByRole('button', { name: 'Try again' }).boundingBox())?.height ?? 0)).toBe(32);
    await page.goto('/?scene=settings-monitoring-none');
    await page.locator('[data-source-state="none"]').waitFor();
    await page.locator('[data-cluster-edit]').tap();
    await page.locator('[data-cluster-window] input').waitFor();
    expect(await small('[role="dialog"]')).toEqual([]);
    expect(await sideways(page)).toBe(0);
  });
});

for (const width of [320, 390]) {
  test.describe(`under a finger at ${String(width)}`, () => {
    test.use({ hasTouch: true, viewport: { width, height: 844 } });

    test('the filter, the tabs above it and the buttons under it take no press of one another', async ({ page }) => {
      for (const scene of ['settings-kubeconfig-12', 'settings-clusters-unread', 'settings-clusters-unread-shared']) {
        await page.goto(`/?scene=${scene}`);
        await page.locator(`${LIST} :is([data-cluster-edit], [data-context]), [data-unread="clusters"]`).first().waitFor();
        const tabs = page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link');
        // On the narrowest phone a tab is as wide as its name.
        const faults = (await touchFaults(tabs)).filter((one) => !one.endsWith('wide'));
        const controls = page.locator(`${LIST} :is(button, input, a):not([data-detail-tip] *)`);
        for (const one of await controls.all()) {
          await one.evaluate((el) => {
            el.scrollIntoView({ block: 'center' });
          });
          faults.push(...(await touchFaults(one)));
        }
        expect(faults, scene).toEqual([]);
      }
      await page.goto('/?scene=settings-kubeconfig-12');
      await expect(page.locator(LIST).getByRole('searchbox')).toBeVisible();
    });
  });
}
