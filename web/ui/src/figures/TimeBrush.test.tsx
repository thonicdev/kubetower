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

  it('moves the handle nearer to a press, then drags it', () => {
    const onSpan = draw([2, 6]);
    const strip = screen.getAllByRole('slider')[0]?.parentElement as HTMLElement;
    strip.setPointerCapture = vi.fn();
    vi.spyOn(strip, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 80, 20));
    fireEvent.pointerDown(strip, { clientX: 70 });
    fireEvent.pointerMove(strip, { clientX: 50 });
    fireEvent.pointerUp(strip);
    fireEvent.pointerMove(strip, { clientX: 40 });
    fireEvent.pointerDown(strip, { clientX: 10 });
    expect(onSpan.mock.calls.map(([s]) => s as Span)).toEqual([[2, 7], [2, 5], [1, 6]]);
  });

  it('says a press before it moves a handle, and when it ends', () => {
    const said: string[] = [];
    render(<TimeBrush bins={[1, 1, 1, 1]} span={[0, 4]} onSpan={() => said.push('moved')} onHold={(on) => said.push(on ? 'held' : 'let go')} say={String} label="Time" ticks={[]} />);
    const strip = screen.getAllByRole('slider')[0]?.parentElement as HTMLElement;
    strip.setPointerCapture = vi.fn();
    fireEvent.pointerDown(strip);
    fireEvent.pointerUp(strip);
    fireEvent.pointerDown(strip);
    fireEvent.pointerCancel(strip);
    expect(said).toEqual(['held', 'moved', 'let go', 'held', 'moved', 'let go']);
  });

  it('says where each handle is', () => {
    draw([2, 6]);
    expect(screen.getAllByRole('slider').map((s) => s.getAttribute('aria-valuetext'))).toEqual(['bin 2', 'bin 6']);
  });
});
