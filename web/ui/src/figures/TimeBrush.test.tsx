import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { TimeBrush, type Span } from './TimeBrush';

afterEach(cleanup);

const draw = (span: Span) => {
  const onSpan = vi.fn();
  render(<TimeBrush bins={[0, 2, 4, 0, 1, 0, 0, 3]} span={span} onSpan={onSpan} say={(b) => `bin ${String(b)}`} label="Time" ticks={[]} />);
  return onSpan;
};

describe('TimeBrush', () => {
  it('moves each handle from the keyboard, never past the other nor the ends', () => {
    const onSpan = draw([3, 4]);
    const from = screen.getByRole('slider', { name: 'Time: from' });
    const to = screen.getByRole('slider', { name: 'Time: to' });
    fireEvent.keyDown(from, { key: 'ArrowRight' });
    fireEvent.keyDown(from, { key: 'PageDown' });
    fireEvent.keyDown(to, { key: 'ArrowLeft' });
    fireEvent.keyDown(to, { key: 'End' });
    fireEvent.keyDown(to, { key: 'a' });
    expect(onSpan.mock.calls.map(([s]) => s as Span)).toEqual([[3, 4], [0, 4], [3, 4], [3, 8]]);
  });

  it('says where each handle is', () => {
    draw([2, 6]);
    expect(screen.getAllByRole('slider').map((s) => s.getAttribute('aria-valuetext'))).toEqual(['bin 2', 'bin 6']);
  });
});
