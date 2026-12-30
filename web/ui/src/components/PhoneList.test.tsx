import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PhoneList, PhoneRow, usePhone } from './PhoneList';

afterEach(() => {
  vi.unstubAllGlobals();
});

function Either(): React.ReactNode {
  return usePhone() ? (
    <PhoneList label="Things">
      <PhoneRow name="one" end="2" data-thing="one">
        <span>more</span>
      </PhoneRow>
      <PhoneRow name="two" />
    </PhoneList>
  ) : (
    <table />
  );
}

describe('a table drawn as a list on a phone', () => {
  it('is the list alone on a phone, each row with its name, its end and its lines', () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(max-width: 639.98px)', addEventListener: () => {}, removeEventListener: () => {} }));
    render(<Either />);
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByRole('list', { name: 'Things' }).children).toHaveLength(2);
    expect(document.querySelector('[data-thing="one"]')?.textContent).toBe('one2more');
    expect(document.querySelectorAll('[data-name]')[1]?.nextElementSibling).toBeNull();
  });

  it('is the table alone everywhere else', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }));
    render(<Either />);
    expect(screen.queryByRole('table')).not.toBeNull();
    expect(screen.queryByRole('list')).toBeNull();
  });
});
