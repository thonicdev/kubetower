import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { TallButton } from './Dock';
import { DEFAULT_HEIGHT, EDGE } from './DockContext';
import { narrowWindow } from './useLogView';

/** The window's height, set and announced as a rotation would. */
function windowOf(height: number): void {
  Object.defineProperty(window, 'innerHeight', { configurable: true, value: height });
  window.dispatchEvent(new Event('resize'));
}

afterEach(() => {
  cleanup();
  windowOf(768);
  vi.unstubAllGlobals();
});

describe('TallButton', () => {
  it('reads as at full height when the panel takes all but the edge, and goes back to its height', () => {
    windowOf(844);
    const resized = vi.fn();
    render(<TallButton height={844 - EDGE} onResize={resized} />);
    const button = screen.getByRole('button', { name: 'Panel back to its height' });
    expect(button.getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(button);
    expect(resized).toHaveBeenCalledWith(DEFAULT_HEIGHT);
  });

  it('asks for the tallest when the panel is shorter', () => {
    windowOf(844);
    const resized = vi.fn();
    render(<TallButton height={DEFAULT_HEIGHT} onResize={resized} />);
    fireEvent.click(screen.getByRole('button', { name: 'Panel at full height' }));
    expect(resized).toHaveBeenCalledWith(Number.POSITIVE_INFINITY);
  });

  it('follows a rotation: a panel at full height in a short window is not in a tall one', () => {
    windowOf(390);
    render(<TallButton height={390 - EDGE} onResize={vi.fn()} />);
    expect(screen.getByRole('button').getAttribute('aria-pressed')).toBe('true');
    act(() => {
      windowOf(844);
    });
    expect(screen.getByRole('button').getAttribute('aria-pressed')).toBe('false');
    act(() => {
      windowOf(390);
    });
    expect(screen.getByRole('button').getAttribute('aria-pressed')).toBe('true');
  });
});

describe('narrowWindow', () => {
  it('is a window under 640px, as the media query says', () => {
    const asked: string[] = [];
    vi.stubGlobal('matchMedia', (query: string) => {
      asked.push(query);
      return { matches: true } as MediaQueryList;
    });
    expect(narrowWindow()).toBe(true);
    vi.stubGlobal('matchMedia', () => ({ matches: false }) as MediaQueryList);
    expect(narrowWindow()).toBe(false);
    expect(asked).toEqual(['(max-width: 639.98px)']);
  });

  it('is false where the window has no matchMedia', () => {
    vi.stubGlobal('matchMedia', undefined);
    expect(narrowWindow()).toBe(false);
  });
});
