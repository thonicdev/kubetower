import { expect, test, type Page } from '@playwright/test';
import { show } from './layoutkit';

/* -------------------------------------------------------------------------- */
/* The menu's Favorites put in order by a drag, mouse and finger (#471)        */
/* -------------------------------------------------------------------------- */

const SECTION = '#menu section[data-group="favourites"]';
/** The order the `menu-favourites` scene starts in, and the one after the
 *  third favorite is dragged to first. */
const AT_FIRST = ['pods', 'extra:events', 'extra:storage', 'services'];
const THIRD_FIRST = ['extra:storage', 'pods', 'extra:events', 'services'];

async function order(page: Page): Promise<string[]> {
  return page.locator(`${SECTION} [data-favourite-row]`).evaluateAll((rows) => rows.map((row) => row.getAttribute('data-favourite-row') ?? ''));
}

/** The Overview's favorite extras, in the order drawn. */
async function overviewExtras(page: Page): Promise<string[]> {
  return page.locator('[data-favourite-extras] [data-favourite-extra]').evaluateAll((links) => links.map((link) => link.getAttribute('data-favourite-extra') ?? ''));
}

async function centre(page: Page, selector: string): Promise<{ x: number; y: number }> {
  const box = await page.locator(selector).boundingBox();
  if (box === null) throw new Error(`${selector} is not drawn`);
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

/** Where the first row's upper half is: a drop there lands before it. */
async function aboveFirst(page: Page): Promise<{ x: number; y: number }> {
  const box = await page.locator(`${SECTION} [data-favourite-row]`).first().boundingBox();
  if (box === null) throw new Error('no first favorite');
  return { x: box.x + box.width / 2, y: box.y + 3 };
}

/** The column, opened where it is folded (a phone). */
async function menuOpen(page: Page): Promise<void> {
  await page.locator('button[data-kinds-at]').first().waitFor();
  if (!(await page.locator('#menu').isVisible())) await page.locator('button[data-kinds-at]').first().click();
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
}

test('at 1280 a mouse drag moves the third favorite to first, and a reload keeps it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'menu-favourites');
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
  await expect.poll(() => order(page)).toEqual(AT_FIRST);
  await expect.poll(() => overviewExtras(page)).toEqual(['events', 'storage']);

  const grip = `${SECTION} [data-grip="extra:storage"]`;
  await page.hover(`${SECTION} [data-favourite-row="extra:storage"]`);
  const from = await centre(page, grip);
  const to = await aboveFirst(page);
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move(to.x, to.y, { steps: 8 });
  // Where it will land, drawn before it lands.
  await expect(page.locator(`${SECTION} [data-favourite-row="pods"] [data-drop-line="before"]`)).toBeVisible();
  await expect(page.locator(`${SECTION} [data-favourite-row="extra:storage"][data-carried]`)).toBeVisible();
  await page.mouse.up();

  await expect.poll(() => order(page)).toEqual(THIRD_FIRST);
  await expect(page.locator(`${SECTION} [data-drop-line]`)).toHaveCount(0);
  // One list: the Overview's favorite extras follow it.
  await expect.poll(() => overviewExtras(page)).toEqual(['storage', 'events']);

  await page.reload();
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
  await expect.poll(() => order(page)).toEqual(THIRD_FIRST);
  await expect.poll(() => overviewExtras(page)).toEqual(['storage', 'events']);
});

// The scene keeps a favorite the column does not draw between the two extras:
// the drop is written against the drawn row it was dropped beside.
test('at 1280 a drag lands beside the drawn row, past a favorite the column does not draw', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'menu-favourites');
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
  await expect.poll(() => order(page)).toEqual(AT_FIRST);

  await page.hover(`${SECTION} [data-favourite-row="pods"]`);
  const from = await centre(page, `${SECTION} [data-grip="pods"]`);
  const services = await page.locator(`${SECTION} [data-favourite-row="services"]`).boundingBox();
  if (services === null) throw new Error('no Services row');
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.mouse.move(services.x + services.width / 2, services.y + 3, { steps: 8 });
  await expect(page.locator(`${SECTION} [data-favourite-row="services"] [data-drop-line="before"]`)).toBeVisible();
  await page.mouse.up();

  await expect.poll(() => order(page)).toEqual(['extra:events', 'extra:storage', 'pods', 'services']);
  // What the server keeps: the undrawn one where it was, Pods before Services.
  const kept = await page.evaluate(() => sessionStorage.getItem('measure.server.kinds'));
  expect((JSON.parse(kept ?? '{}') as { favourites: Record<string, string[]> }).favourites['prod-eu-west']).toEqual([
    'extra:events',
    'certificates.cert-manager.io',
    'extra:storage',
    'pods',
    'services',
  ]);
});

test('at 1280 a drag released outside the section changes nothing', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'menu-favourites');
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
  await expect.poll(() => order(page)).toEqual(AT_FIRST);

  const grip = `${SECTION} [data-grip="extra:storage"]`;
  await page.hover(`${SECTION} [data-favourite-row="extra:storage"]`);
  const from = await centre(page, grip);
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  const to = await aboveFirst(page);
  await page.mouse.move(to.x, to.y, { steps: 6 });
  await expect(page.locator(`${SECTION} [data-drop-line]`)).toHaveCount(1);
  // Out over the page: no line, and the release moves nothing.
  await page.mouse.move(700, to.y, { steps: 6 });
  await expect(page.locator(`${SECTION} [data-drop-line]`)).toHaveCount(0);
  await page.mouse.up();
  await page.waitForTimeout(200);
  expect(await order(page)).toEqual(AT_FIRST);
});

test.describe('at 390 with a touch screen', () => {
  test.use({ viewport: { width: 390, height: 800 }, hasTouch: true });

  test('a finger drag moves the third favorite to first, with no sideways scroll, and a reload keeps it', async ({ page }) => {
    await show(page, 'menu-favourites');
    await menuOpen(page);
    await expect.poll(() => order(page)).toEqual(AT_FIRST);
    // No hover on a touch screen: the grip is drawn anyway.
    const grip = `${SECTION} [data-grip="extra:storage"]`;
    await expect(page.locator(grip)).toHaveCSS('opacity', '1');

    const from = await centre(page, grip);
    const to = await aboveFirst(page);
    const cdp = await page.context().newCDPSession(page);
    const sideways: number[] = [];
    const scrolled = (): Promise<number> =>
      page.evaluate(() => {
        const inside = [...document.querySelectorAll<HTMLElement>('#menu, #menu *')].reduce((most, one) => Math.max(most, one.scrollLeft), 0);
        return Math.max(window.scrollX, document.scrollingElement?.scrollLeft ?? 0, inside);
      });
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: from.x, y: from.y }] });
    const steps = 10;
    for (let step = 1; step <= steps; step += 1) {
      // A finger is never quite straight: a sideways drift on the way.
      const x = from.x + (to.x - from.x) * (step / steps) + (step % 2 === 0 ? 6 : -6);
      const y = from.y + (to.y - from.y) * (step / steps);
      await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y }] });
      sideways.push(await scrolled());
    }
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: to.x, y: to.y }] });
    await expect(page.locator(`${SECTION} [data-favourite-row="pods"] [data-drop-line="before"]`)).toBeVisible();
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });

    await expect.poll(() => order(page)).toEqual(THIRD_FIRST);
    sideways.push(await scrolled());
    console.log(`390, touch drag: sideways scroll during the drag ${sideways.join(', ')}`);
    expect(Math.max(...sideways), 'the drag scrolled sideways').toBe(0);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(wide, 'the page is wider than the phone').toBeLessThanOrEqual(390);

    await page.reload();
    await menuOpen(page);
    await expect.poll(() => order(page)).toEqual(THIRD_FIRST);
  });
});

// In a real browser a row React moves loses the focus it held, which jsdom
// does not reproduce: the focus is given back to it.
test('at 1280 Alt+Down and Alt+Up move the focused favorite and the focus stays on it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await show(page, 'menu-favourites');
  await page.locator(`${SECTION} [data-favourite-row]`).first().waitFor();
  await expect.poll(() => order(page)).toEqual(AT_FIRST);
  const focused = (): Promise<string | null> =>
    page.evaluate(() => document.activeElement?.closest('[data-favourite-row]')?.getAttribute('data-favourite-row') ?? null);

  await page.locator(`${SECTION} [data-favourite-row="pods"] a`).focus();
  await page.keyboard.press('Alt+ArrowDown');
  await expect.poll(() => order(page)).toEqual(['extra:events', 'pods', 'extra:storage', 'services']);
  expect(await focused()).toBe('pods');
  await page.keyboard.press('Alt+ArrowDown');
  await expect.poll(() => order(page)).toEqual(['extra:events', 'extra:storage', 'pods', 'services']);
  expect(await focused()).toBe('pods');
  await page.keyboard.press('Alt+ArrowUp');
  await expect.poll(() => order(page)).toEqual(['extra:events', 'pods', 'extra:storage', 'services']);
  expect(await focused()).toBe('pods');
});
