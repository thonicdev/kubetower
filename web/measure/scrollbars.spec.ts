import { expect, test, type Page } from '@playwright/test';

/* The console's own scrollbar, in a browser that draws them. */

test.use({ colorScheme: 'dark', launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

const bar = (page: Page) =>
  page.evaluate(() => {
    const probe = document.createElement('div');
    probe.style.cssText = 'position:absolute;width:50px;height:50px;overflow:scroll';
    document.body.append(probe);
    const width = probe.offsetWidth - probe.clientWidth;
    probe.remove();
    const luminance = (color: string) => {
      const canvas = document.createElement('canvas').getContext('2d');
      if (canvas === null) throw new Error('no canvas');
      canvas.fillStyle = color;
      canvas.fillRect(0, 0, 1, 1);
      const [r = 0, g = 0, b = 0] = [...canvas.getImageData(0, 0, 1, 1).data].map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const root = getComputedStyle(document.documentElement);
    const thumb = luminance(getComputedStyle(document.documentElement, '::-webkit-scrollbar-thumb').backgroundColor);
    const contrast = ['--color-bg', '--color-panel', '--color-panel-2'].map((name) => {
      const ground = luminance(root.getPropertyValue(name));
      return (Math.max(thumb, ground) + 0.05) / (Math.min(thumb, ground) + 0.05);
    });
    return { width, contrast };
  });

test('with a mouse the bar is thin, and reads on the three grounds of the console', async ({ page }) => {
  await page.goto('/?scene=overview');
  await page.locator('[data-capacity]').first().waitFor();
  const { width, contrast } = await bar(page);
  expect(width).toBe(8);
  expect(Math.min(...contrast), contrast.map((one) => one.toFixed(2)).join(', ')).toBeGreaterThanOrEqual(3);
});

test('with forced colors the browser keeps its own bar', async ({ page }) => {
  await page.emulateMedia({ forcedColors: 'active' });
  await page.goto('/?scene=overview');
  await page.locator('[data-capacity]').first().waitFor();
  expect((await bar(page)).width).toBeGreaterThan(8);
});

test.describe('on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test('the bar takes no room', async ({ page }) => {
    await page.goto('/?scene=overview');
    await page.locator('[data-capacity]').first().waitFor();
    expect((await bar(page)).width).toBe(0);
  });
});
