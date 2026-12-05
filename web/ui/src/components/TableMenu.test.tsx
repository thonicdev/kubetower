import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { TableMenu } from './TableMenu';

/**
 * The row height toggle. Reset is at the foot of the Columns menu
 * (`ColumnMenu.test.tsx`), so nothing here opens a menu.
 */

function show(compact: boolean): ReturnType<typeof vi.fn> {
  const onDensity = vi.fn();
  render(<TableMenu compact={compact} onDensity={onDensity} />);
  return onDensity;
}

describe('the table menu', () => {
  it('draws compact rows as a toggle in the row, its state pressed and accented', () => {
    const onDensity = show(false);
    const toggle = screen.getByRole('button', { name: 'Compact rows' });
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    expect(toggle.className).not.toContain('border-accent');
    fireEvent.click(toggle);
    expect(onDensity).toHaveBeenCalledWith(true);

    cleanup();
    const on = show(true);
    const pressed = screen.getByRole('button', { name: 'Compact rows' });
    expect(pressed.getAttribute('aria-pressed')).toBe('true');
    expect(pressed.className).toContain('border-accent');
    fireEvent.click(pressed);
    expect(on).toHaveBeenCalledWith(false);
  });

  it('is the toggle alone: no ⋯ beside it', () => {
    show(false);
    expect(screen.getAllByRole('button')).toHaveLength(1);
    expect(screen.queryByRole('button', { name: 'More table options' })).toBeNull();
  });
});
