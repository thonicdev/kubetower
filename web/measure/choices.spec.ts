import { gzipSync } from 'node:zlib';
import { expect, test } from '@playwright/test';
import { sideways } from './sideways';
import { touchFaults } from './touch';

/* The one small choice, on its four places: one height and one frame, small
 * on a phone too, where a finger's 44 px are past the drawing. The one that is
 * on is seen by its background and by its words, which the others have muted. */
const PLACES = [
  ['console-extra-kafka-cluster', 'Topics as'],
  ['console-extra-redis-instance', 'Key list layout'],
  ['console-extra-redis-instance', 'String layout'],
  ['console-extra-events', 'Window'],
] as const;

for (const width of [320, 390, 1280]) {
  test.describe(`at ${String(width)}`, () => {
    // Touch without `isMobile`, as phone.spec does.
    test.use({ viewport: { width, height: 844 }, hasTouch: width < 640 });
    for (const [scene, name] of PLACES) {
      test(`${name} has the shared look`, async ({ page }) => {
        await page.goto(`/?scene=${scene}`);
        if (name === 'String layout') await page.locator('[data-key="session:ab12"] button').first().click();
        const group = page.locator('main').getByRole('group', { name, exact: true });
        await expect(group.locator('[aria-pressed="true"]')).toHaveCount(1);
        const look = await group.evaluate((e) => ({
          radius: getComputedStyle(e).borderRadius,
          heights: [...new Set([...e.children].map((b) => Math.round(b.getBoundingClientRect().height)))],
          tall: Math.round(e.getBoundingClientRect().height),
          out: e.getBoundingClientRect().right - window.innerWidth,
        }));
        expect(look.heights).toHaveLength(1);
        expect(look.tall).toBeGreaterThanOrEqual(28);
        expect(look.tall).toBeLessThanOrEqual(32);
        if (width < 640) {
          await group.evaluate((e) => e.scrollIntoView({ block: 'center' }));
          expect(await touchFaults(group.getByRole('button'))).toEqual([]);
        }
        if (name === 'String layout' && width === 390) {
          // What was decoded stays beside the choice.
          const [choice, mark] = [await group.boundingBox(), await page.locator('[data-decoded]').first().boundingBox()];
          expect(mark?.y ?? 0).toBeLessThan((choice?.y ?? 0) + (choice?.height ?? 0));
        }
        expect(look.radius).toBe('7px');
        const seen = await group.evaluate((e) => {
          const pen = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
          const over = (colors: string[]): number[] => {
            pen.clearRect(0, 0, 1, 1);
            for (const color of colors) { pen.fillStyle = color; pen.fillRect(0, 0, 1, 1); }
            return [...pen.getImageData(0, 0, 1, 1).data.slice(0, 3)];
          };
          const light = (rgb: number[]): number => {
            const [r = 0, g = 0, b = 0] = rgb.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
            return 0.2126 * r + 0.7152 * g + 0.0722 * b;
          };
          const ratio = (a: number[], b: number[]): number => (Math.max(light(a), light(b)) + 0.05) / (Math.min(light(a), light(b)) + 0.05);
          const under = (one: Element | null): string[] => (one === null ? [] : [...under(one.parentElement), getComputedStyle(one).backgroundColor]);
          const read = (one: Element) => {
            const back = under(one);
            return { back: over(back).join(), word: over([...back, getComputedStyle(one).color]).join(), contrast: ratio(over([...back, getComputedStyle(one).color]), over(back)), opacity: getComputedStyle(one).opacity, line: getComputedStyle(one).textDecorationLine };
          };
          const off = e.querySelector<HTMLButtonElement>('[aria-pressed="false"]')!;
          const [is, not] = [read(e.querySelector('[aria-pressed="true"]')!), read(off)];
          off.disabled = true;
          const cannot = read(off);
          off.disabled = false;
          return { is, not, cannot };
        });
        expect(seen.is.back).not.toBe(seen.not.back);
        expect(seen.is.word).not.toBe(seen.not.word);
        expect(seen.not.contrast).toBeGreaterThanOrEqual(4.5);
        expect(seen.is.contrast).toBeGreaterThan(seen.not.contrast * 1.5);
        // One that cannot be made is read as well as one that is off, and is not taken for it.
        expect(seen.cannot.contrast).toBeGreaterThanOrEqual(4.5);
        expect([seen.not.opacity, seen.cannot.opacity]).toEqual(['1', '1']);
        expect([seen.is.line, seen.not.line, seen.cannot.line]).toEqual(['none', 'none', 'line-through']);
        const folds = page.locator('[data-folds]');
        if (name === 'Key list layout') {
          const tops = await folds.getByRole('button').evaluateAll((all) => all.map((one) => [Math.round(one.getBoundingClientRect().top), one.getClientRects().length]));
          expect(tops).toHaveLength(2);
          expect(tops[0]).toEqual(tops[1]);
          // Side by side, and not one word.
          const [first, second] = [await folds.getByRole('button').first().boundingBox(), await folds.getByRole('button').last().boundingBox()];
          expect((second?.x ?? 0) - (first?.x ?? 0) - (first?.width ?? 0)).toBeGreaterThanOrEqual(6);
        }
        if (width === 1280) {
          const off = group.locator('[aria-pressed="false"]').first();
          const word = (): Promise<string> => off.evaluate((e) => getComputedStyle(e).color);
          const rest = await word();
          await off.hover();
          expect(await word()).not.toBe(rest);
        }
        expect(look.out).toBeLessThanOrEqual(0);
        expect(await sideways(page)).toBe(0);
      });
    }
    // Beside the choice where there is room, under it where there is none.
    test('a long mark leaves the choice whole', async ({ page }) => {
      const json = '{"user":"ada","cart":"cart:1042","items":3,"eur":true}';
      const value = gzipSync(Buffer.from(json).toString('base64')).toString('base64');
      await page.goto('/?scene=console-extra-redis-instance');
      const key = page.locator('[data-key="session:ab12"] button').first();
      await key.waitFor();
      await page.evaluate((stored) => {
        const real = window.fetch.bind(window);
        window.fetch = async (input, init) => {
          const answer = await real(input, init);
          if (!(input instanceof Request ? input.url : String(input)).includes('/key?')) return answer;
          const body = (await answer.json()) as { key: { entries: { value: string }[] } };
          body.key.entries = [{ value: stored }];
          return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
        };
      }, value);
      await key.click();
      const mark = page.locator('[data-decoded="base64 → gzip → base64 → JSON"]');
      await expect(mark).toBeVisible();
      const group = page.locator('main').getByRole('group', { name: 'String layout', exact: true });
      const [choice, words] = [await group.boundingBox(), await mark.boundingBox()];
      expect(choice?.height ?? 99).toBeLessThanOrEqual(32);
      // One line of words, whole.
      expect(words?.height ?? 99).toBeLessThanOrEqual(20);
      expect((words?.x ?? 999) + (words?.width ?? 0)).toBeLessThanOrEqual(width);
      expect(await sideways(page)).toBe(0);
    });
  });
}
