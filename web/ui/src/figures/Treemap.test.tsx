import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { squarify, Treemap } from './Treemap';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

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

describe('Treemap', () => {
  const wide = () => vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 800, 320));
  const small = () => [...document.querySelectorAll('[data-small-area]')].map((e) => e.getAttribute('data-small-area'));

  it('names above it what is wrong and too small for a name, the worst first, and nothing else', () => {
    wide();
    render(
      <Treemap
        label="Sizes"
        height={320}
        onMore={() => {}}
        areas={[
          { key: 'large', value: 1e9, level: 'bad', label: 'large', sub: '' },
          { key: 'slow', value: 2, level: 'warn', label: 'slow', sub: '' },
          { key: 'calm', value: 2, level: 'ok', label: 'calm', sub: '' },
          { key: 'gone', value: 1, level: 'bad', label: 'gone', sub: '1 B', wrong: '1 offline' },
        ]}
      />,
    );
    expect(small()).toEqual(['gone', 'slow']);
    expect(document.querySelector('[data-small-area="gone"]')?.textContent).toBe('gone1 offline');
  });

  it('names twenty-four, and counts the others', () => {
    wide();
    const more = vi.fn();
    render(<Treemap label="Sizes" height={320} onMore={more} areas={[{ key: 'large', value: 1e12, level: 'ok', label: 'large', sub: '' }, ...Array.from({ length: 30 }, (_, i) => ({ key: String(i), value: 1, level: 'warn' as const, label: String(i), sub: '' }))]} />);
    expect(small()).toHaveLength(24);
    const button = document.querySelector('[data-more-small]') as Element;
    expect(button.textContent).toBe('+6');
    fireEvent.click(button);
    expect(more).toHaveBeenCalledOnce();
  });
});
