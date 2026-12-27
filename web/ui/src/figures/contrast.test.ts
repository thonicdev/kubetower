import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

const THEME = readFileSync(join(import.meta.dirname, '../../../app/theme.css'), 'utf8');

type Rgb = readonly [number, number, number];

function token(name: string): Rgb {
  const hex = new RegExp(`^\\s*--${name}:\\s*#([0-9a-f]{6});`, 'im').exec(THEME)?.[1];
  if (hex === undefined) throw new Error(`theme.css has no #rrggbb for --${name}`);
  return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16)) as unknown as Rgb;
}

const over = (top: Rgb, under: Rgb, share: number): Rgb => top.map((c, i) => c * share + (under[i] ?? 0) * (1 - share)) as unknown as Rgb;

function luminance(c: Rgb): number {
  const [r = 0, g = 0, b = 0] = c.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function ratio(a: Rgb, b: Rgb): number {
  const [hi = 0, lo = 0] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const surfaces: readonly (readonly [string, Rgb])[] = [
  ['the page', token('color-bg')],
  ['a panel', token('color-panel')],
  ['a raised panel', token('color-panel-2')],
];

describe('the colors that are read', () => {
  it.each([...surfaces, ['a selected row', over(token('color-accent'), token('color-panel-2'), 0.25)] as const])('a link is 4.5:1 or more on %s', (_, surface) => {
    expect(ratio(token('text-color-accent'), surface)).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps white readable on a button', () => {
    expect(ratio([255, 255, 255], token('color-accent'))).toBeGreaterThanOrEqual(4.5);
  });

  // A shape needs 3:1, not a text's 4.5:1.
  it.each(['color-deck', 'color-ok', 'color-busy', 'color-bad', 'color-warn', 'color-muted'])('a mark in %s is seen on every surface', (name) => {
    for (const [, surface] of surfaces) expect(ratio(token(name), surface)).toBeGreaterThanOrEqual(3);
  });
});
