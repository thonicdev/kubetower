import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { IsoScene, type Stack } from './iso';
import type { Level } from './level';

afterEach(cleanup);

const stack = (level: Level, filled: number | null): Stack => ({ key: 'one', gx: 0, gy: 0, level, plates: 3, filled });
const shapes = (level: Level, filled: number | null) => {
  const { container } = render(<IsoScene stacks={[stack(level, filled)]} />);
  const n = container.querySelectorAll('[data-stack] > *').length;
  cleanup();
  return n;
};

describe('a stack', () => {
  it('has a mark where it is in trouble, its height unread included', () => {
    for (const level of ['bad', 'warn', 'busy'] as const) {
      expect(shapes(level, null)).toBe(shapes('ok', null) + 1);
      expect(shapes(level, 3)).toBe(shapes('ok', 3) + 1);
    }
  });

  it('has none where nobody knows its state', () => {
    expect(shapes('unknown', null)).toBe(shapes('ok', null));
    expect(shapes('unknown', 3)).toBe(shapes('ok', 3));
  });
});
