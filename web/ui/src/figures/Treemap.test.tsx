import { describe, expect, it } from 'vitest';

import { squarify } from './Treemap';

describe('squarify', () => {
  const values = [600, 300, 150, 80, 40, 20, 8, 2];
  const boxes = squarify(values, 800, 320);

  it('gives each value its share of the surface', () => {
    const sum = values.reduce((a, b) => a + b, 0);
    boxes.forEach((b, i) => {
      expect((b.w * b.h) / (800 * 320)).toBeCloseTo((values[i] ?? 0) / sum, 6);
    });
  });

  it('stays in its room, no two boxes over each other', () => {
    for (const [i, a] of boxes.entries()) {
      expect(a.x + a.w).toBeLessThanOrEqual(800.001);
      expect(a.y + a.h).toBeLessThanOrEqual(320.001);
      for (const b of boxes.slice(i + 1)) {
        const wide = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
        const high = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
        expect(wide > 0.001 && high > 0.001).toBe(false);
      }
    }
  });

  it('draws nothing where there is nothing to weigh, or no room yet', () => {
    expect(squarify([], 800, 320)).toEqual([]);
    expect(squarify([0, 0], 800, 320)).toEqual([]);
    expect(squarify(values, 0, 320)).toEqual([]);
  });
});
