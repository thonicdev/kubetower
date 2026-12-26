import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { LEVELS, Mark, ink, rank, worst } from './level';

describe('the states', () => {
  it('are told apart without their color', () => {
    const shapes = LEVELS.map((level) => {
      const { container, unmount } = render(<Mark level={level} />);
      const drawn = container.innerHTML.replace(/var\(--color-[a-z]+\)/g, 'ink').replace(/data-mark="[a-z]+"/g, '');
      unmount();
      return drawn;
    });
    expect(new Set(shapes).size).toBe(LEVELS.length);
  });

  it('go worst first, and a group takes its worst', () => {
    expect([...LEVELS].sort((a, b) => rank(a) - rank(b))).toEqual(['bad', 'warn', 'busy', 'unknown', 'off', 'ok']);
    expect(worst(['ok', 'busy', 'warn'])).toBe('warn');
    expect(worst(['ok', 'ok'])).toBe('ok');
  });

  it('say nothing was read of an empty group, not that it is fine', () => {
    expect(worst([])).toBe('unknown');
  });

  it('draw what is fine in the logo’s blue, not in the green of a pill', () => {
    expect(ink('ok')).toBe('var(--color-deck)');
  });

  it('are an image only when they are named', () => {
    const { rerender, container } = render(<Mark level="bad" />);
    expect(container.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    rerender(<Mark level="bad" label="Not ready" />);
    expect(screen.getByRole('img', { name: 'Not ready' })).toBeTruthy();
  });
});
