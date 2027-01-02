import { expect, test, type Page } from '@playwright/test';

/*
 * A write the cluster refused, on the two dialogs that say it: one object, and
 * a set. The badge says who refused, the cluster's sentence is under it, and
 * neither is cut nor scrolls sideways - with names and sentences as long as a
 * cluster makes them.
 */

const WIDTHS = [320, 390, 1280] as const;

const LONG = 'checkout-api-with-a-very-long-deployment-name-7c9b6d5f48-x2k9p';
const POLICY =
  'admission webhook "validate.policy.example.com" denied the request: resource Pod/shop/' +
  `${LONG} was blocked due to the following policies: require-labels: autogen-check-team: validation error at /metadata/labels/team/`;

const row = (name: string, code: string, message: string): object => ({
  target: { kind: 'pods', namespace: 'shop', name },
  ok: false,
  message,
  reason: { code, message },
});
const SET = {
  succeeded: 1,
  failed: 6,
  summary: '1 done, 6 refused.',
  results: [
    row('ledger-0', 'disruption_budget', "Cannot evict pod as it would violate the pod's disruption budget."),
    row('api-1', 'quota_exceeded', 'pods "api-1" is forbidden: exceeded quota: compute, requested: pods=1, used: pods=20, limited: pods=20'),
    row(LONG, 'admission_denied', POLICY),
    row('api-2', 'verb_denied', 'User "jane" cannot delete resource "pods" in API group "" in the namespace "shop"'),
    row('api-3', 'cluster_error', 'Internal error occurred: etcdserver: no leader'),
    row('api-4', 'write_refused', 'the cluster refused the change: pods "api-4" not found'),
    { target: { kind: 'pods', namespace: 'shop', name: 'mailer-0' }, ok: true },
  ],
};

const target = (name: string, more: object = {}): object => ({ kind: 'pods', namespace: 'shop', name, ...more });
/** A set before it is confirmed: some of its rows are refused already. */
const PREVIEW = {
  token: 'p',
  expiresAt: '2999-01-01T00:00:00Z',
  sentence: 'Delete 4 pods.',
  facts: {
    verb: 'delete',
    button: 'Delete 4 pods',
    count: 4,
    destructive: true,
    irreversible: true,
    targets: [
      target(LONG),
      target('api-1', { refused: true, code: 'verb_denied', note: 'User "jane" cannot delete resource "pods" in API group "" in the namespace "shop"' }),
      target(LONG.replace('x2k9p', 'q7m4d'), { refused: true, code: 'not_told_yet', note: POLICY }),
      target('api-2', { note: 'owned by nothing' }),
    ],
    confirmation: { kind: 'count', expected: '4', label: 'Type 4 to confirm' },
  },
};

/** Answer the act itself, or what `at` names, and leave every other read and preview to the scene. */
async function answer(page: Page, status: number, body: object, at = '/(actions|bulk)$'): Promise<void> {
  await page.evaluate(
    (given) => {
      const real = window.fetch.bind(window);
      window.fetch = (input, init) => {
        const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        const path = new URL(raw, window.location.href).pathname;
        if (!new RegExp(given.at).test(path)) return real(input, init);
        return Promise.resolve(
          new Response(JSON.stringify(given.body), {
            status: given.status,
            headers: { 'Content-Type': given.status === 200 ? 'application/json' : 'application/problem+json' },
          }),
        );
      };
    },
    { status, body, at },
  );
}

/** What of the dialog is cut, wider than its box, or past the window. */
const outside = (page: Page): Promise<string[]> =>
  page.getByRole('dialog').evaluate((box) =>
    [box, ...box.querySelectorAll<HTMLElement>('*')].flatMap((el) => {
      const at = el.getBoundingClientRect();
      const wide = el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).overflowX !== 'visible';
      return at.width > 0 && (at.left < -0.5 || at.right > window.innerWidth + 0.5 || wide)
        ? [`${el.tagName}: ${(el.textContent ?? '').slice(0, 40)}`]
        : [];
    }),
  );

const confirm = async (page: Page, typed: string): Promise<void> => {
  const dialog = page.getByRole('dialog');
  await dialog.waitFor();
  const field = dialog.locator('input[type="text"]');
  if ((await field.count()) > 0) await field.fill(typed);
  await dialog.locator('[data-commit]').click();
};

for (const width of WIDTHS) {
  test(`at ${String(width)}, a refused act says who refused it, and the cluster's sentence under it`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-drawer-pods-delete');
    const verb = page.locator('#drawer').getByRole('button', { name: 'Delete', exact: true });
    await verb.waitFor();
    await answer(page, 403, { type: 'about:blank', title: 'Refused', status: 403, code: 'admission_denied', detail: POLICY });
    await verb.press('Enter');
    await confirm(page, 'x');

    const said = page.locator('[role="dialog"] [data-write-refused="admission_denied"]');
    await expect(said).toBeVisible();
    const badge = await said.locator('[data-tone="warn"]').boundingBox();
    const sentence = await said.getByText(POLICY).boundingBox();
    if (badge === null || sentence === null) throw new Error('the refusal is not drawn');
    expect(sentence.y).toBeGreaterThanOrEqual(badge.y + badge.height);
    expect(await outside(page)).toEqual([]);
  });

  test(`at ${String(width)}, each refused row of a set says who refused it`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-pods-bulk');
    const box = page.getByRole('checkbox', { name: /^Select [^ ]+\/[^ ]+$/ });
    await box.first().waitFor();
    await box.first().press('Space');
    await answer(page, 200, SET);
    await page.locator('#bulk-bar').getByRole('button', { name: 'Delete' }).press('Enter');
    await confirm(page, '30');

    const rows = page.locator('[role="dialog"] li[data-refusal]');
    await expect(rows).toHaveCount(6);
    expect(await rows.locator('[data-tone]').evaluateAll((all) => all.map((el) => [el.textContent, el.getAttribute('data-tone')]))).toEqual([
      ['Disruption budget', 'warn'],
      ['Quota', 'warn'],
      ['Policy', 'warn'],
      ['Missing right', 'warn'],
      ['Cluster error', 'bad'],
      ['Refused', 'warn'],
    ]);
    for (const one of await rows.all()) {
      const badge = await one.locator('[data-tone]').boundingBox();
      const sentence = await one.locator(':scope > span').last().boundingBox();
      if (badge === null || sentence === null) throw new Error('a row is not drawn');
      expect(sentence.y).toBeGreaterThanOrEqual(badge.y + badge.height - 1);
      // Level with the name, or under it where both do not fit on a line.
      const name = await one.locator(':scope > span').first().boundingBox();
      if (name === null) throw new Error('a row has no name');
      const level = Math.abs(name.y + name.height / 2 - (badge.y + badge.height / 2));
      if (badge.y < name.y + name.height - 1) expect(level).toBeLessThanOrEqual(2);
    }
    expect(await outside(page)).toEqual([]);
  });

  test(`at ${String(width)}, the preview of a set says who refuses a row, and the sentence under it`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/?scene=console-pods-bulk');
    const box = page.getByRole('checkbox', { name: /^Select [^ ]+\/[^ ]+$/ });
    await box.first().waitFor();
    await box.first().press('Space');
    await answer(page, 200, PREVIEW, '/bulk/preview$');
    await page.locator('#bulk-bar').getByRole('button', { name: 'Delete' }).press('Enter');

    const rows = page.locator('[role="dialog"] li');
    await expect(rows).toHaveCount(4);
    const said = rows.filter({ has: page.locator('[data-tone]') });
    await expect(said.locator('[data-tone="warn"]')).toHaveText(['Missing right', 'Refused']);
    for (const one of await said.all()) {
      const badge = await one.locator('[data-tone]').boundingBox();
      const sentence = await one.locator('p').boundingBox();
      if (badge === null || sentence === null) throw new Error('a row is not drawn');
      expect(sentence.y).toBeGreaterThanOrEqual(badge.y + badge.height - 1);
    }
    expect(await outside(page)).toEqual([]);
  });
}
