import { expect, test, type Page } from '@playwright/test';

/* -------------------------------------------------------------------------- */
/* Where the keyboard goes when a confirmation closes                         */
/* -------------------------------------------------------------------------- */

/*
 * Real key presses, with a preview slow enough for the verb's button to have
 * lost the focus by the time its confirmation opens. Without `StrictMode`
 * (`strict=off`): its second mount of the dialog moves the focus once more, and
 * the app as built does not do that.
 */

const KEYS = ['Enter', 'Space'] as const;

function plan(verb: string): object {
  return {
    token: 'plan-1',
    expiresAt: '2099-01-01T00:00:00Z',
    expiresIn: 120,
    sentence: `${verb} one pod.`,
    facts: {
      verb,
      button: 'Go',
      count: 1,
      destructive: false,
      targets: [{ kind: 'Pod', namespace: 'observability', name: 'web' }],
      diff: '+a\n',
    },
  };
}

/** Answer some paths from here, and any preview after 400 ms. */
async function serve(page: Page, answers: Record<string, unknown>): Promise<void> {
  await page.evaluate((given) => {
    const real = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      const path = new URL(raw, window.location.href).pathname;
      if (path.endsWith('/preview')) await new Promise((done) => setTimeout(done, 400));
      const key = Object.keys(given).find((one) => path.endsWith(one));
      if (key === undefined) return real(input, init);
      return new Response(JSON.stringify(given[key]), { status: 200, headers: { 'Content-Type': 'application/json' } });
    };
  }, answers);
}

/** The headings of the dialogs that are up. */
const dialogs = (page: Page): Promise<string[]> => page.locator('[role="dialog"] h2').allTextContents();

for (const key of KEYS) {
  test(`${key} on Back returns to Review, in the editor that is still open`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/?scene=console-pods-create&strict=off');
    const plus = page.getByRole('button', { name: 'Create a Pod' });
    await plus.waitFor();
    await serve(page, {
      '/create/template': { state: 'ok', data: { document: 'apiVersion: v1\nkind: Pod\nmetadata:\n  name: a\n', kind: 'Pod' } },
      '/create/preview': plan('create'),
    });
    await plus.click();
    const next = page.locator('[role="dialog"] button[type="submit"]');
    const code = page.locator('.cm-content');
    await next.or(code).first().waitFor();
    if (await next.isVisible()) await next.click();
    await code.press('End');
    await page.keyboard.type(' ');

    const review = page.getByRole('button', { name: 'Review', exact: true });
    await review.press('Enter');
    const back = page.getByRole('button', { name: 'Back', exact: true });
    await back.waitFor();
    const editor = (await dialogs(page)).slice(0, 1);
    await back.press(key);
    await expect(back).toHaveCount(0);
    await page.waitForTimeout(300);
    expect(await dialogs(page), 'the key that closed the confirmation acted on something else').toEqual(editor);
    await expect(review, 'the keyboard is not back on Review').toBeFocused();
  });

  test(`${key} on Cancel returns to the selection bar's Delete and opens no drawer`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/?scene=console-pods-bulk&strict=off');
    const box = page.getByRole('checkbox', { name: /^Select [^ ]+\/[^ ]+$/ }).nth(25);
    await box.waitFor();
    await serve(page, {});
    await box.press('Space');
    const remove = page.locator('#bulk-bar').getByRole('button', { name: 'Delete', exact: true });
    await remove.press('Enter');
    const cancel = page.getByRole('dialog', { name: /^Delete/ }).getByRole('button', { name: 'Cancel', exact: true });
    await cancel.press(key);
    await expect(cancel).toHaveCount(0);
    await page.waitForTimeout(300);
    await expect(page.locator('#drawer'), 'a drawer nobody asked for is open').toBeHidden();
    expect(await dialogs(page)).toEqual([]);
    await expect(remove, 'the keyboard is not back on Delete').toBeFocused();
  });
}

test("Escape on a confirmation opened in the drawer returns to the drawer's Delete", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/?scene=console-drawer-pods-delete&strict=off');
  const remove = page.locator('#drawer').getByRole('button', { name: 'Delete', exact: true });
  await remove.waitFor();
  await serve(page, {});
  await remove.press('Enter');
  const confirm = page.getByRole('dialog', { name: /^Delete/ });
  await confirm.waitFor();
  await page.keyboard.press('Escape');
  await expect(confirm).toHaveCount(0);
  await expect(remove, "the keyboard is not back on the drawer's Delete").toBeFocused();
});

test('Enter held down on Cancel does not press Delete again, nor open the row that takes the keyboard', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/?scene=console-pods-bulk&strict=off');
  const box = page.getByRole('checkbox', { name: /^Select [^ ]+\/[^ ]+$/ }).nth(25);
  await box.waitFor();
  await serve(page, {});
  await box.press('Space');
  const remove = page.locator('#bulk-bar').getByRole('button', { name: 'Delete', exact: true });
  const cancel = page.getByRole('dialog', { name: /^Delete/ }).getByRole('button', { name: 'Cancel', exact: true });

  /** Enter on Cancel, down long enough to repeat, then up. */
  const hold = async (): Promise<void> => {
    await cancel.focus();
    for (let press = 0; press < 4; press += 1) await page.keyboard.down('Enter');
    await expect(cancel).toHaveCount(0);
    await page.keyboard.up('Enter');
    // Past the preview a second press of Delete would have asked for.
    await page.waitForTimeout(700);
    expect(await dialogs(page), 'the held key pressed Delete again').toEqual([]);
    await expect(page.locator('#drawer'), 'the held key opened a row').toBeHidden();
  };

  await remove.press('Enter');
  await cancel.waitFor();
  await hold();
  await expect(remove).toBeFocused();

  // The bar gone while its confirmation is up: the list takes the keyboard.
  await remove.press('Enter');
  await cancel.waitFor();
  await page.addStyleTag({ content: '#bulk-bar { visibility: hidden }' });
  await hold();
  await expect(page.locator('#page tbody tr[data-rowid]').first()).toBeFocused();
});
