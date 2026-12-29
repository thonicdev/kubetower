import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { RefreshButton } from './RefreshButton';

const button = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Refresh' });
const arrow = () => button().querySelector('svg')?.getAttribute('class') ?? '';

describe('RefreshButton', () => {
  it('is named Refresh, hides its arrow, and reads on a click', () => {
    const onRefresh = vi.fn();
    render(<RefreshButton reading={false} onRefresh={onRefresh} />);
    expect(button().textContent).toBe('Refresh');
    expect(button().disabled).toBe(false);
    expect(button().getAttribute('aria-busy')).toBe('false');
    expect(button().querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(arrow()).not.toContain('animate-spin');
    fireEvent.click(button());
    expect(onRefresh).toHaveBeenCalledOnce();
  });

  it('keeps its word while it reads, is busy and disabled, and turns its arrow unless motion is reduced', () => {
    const onRefresh = vi.fn();
    render(<RefreshButton reading onRefresh={onRefresh} />);
    expect(button().textContent).toBe('Refresh');
    expect(button().disabled).toBe(true);
    expect(button().getAttribute('aria-busy')).toBe('true');
    expect(arrow().split(' ')).toEqual(expect.arrayContaining(['animate-spin', 'motion-reduce:animate-none']));
    fireEvent.click(button());
    expect(onRefresh).not.toHaveBeenCalled();
  });

  it('is disabled and not busy where nothing can be read yet', () => {
    render(<RefreshButton reading={false} disabled onRefresh={() => undefined} />);
    expect(button().disabled).toBe(true);
    expect(button().getAttribute('aria-busy')).toBe('false');
  });
});
