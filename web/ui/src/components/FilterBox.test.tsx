// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { FilterBox } from './FilterBox';

afterEach(() => vi.unstubAllGlobals());

describe('FilterBox', () => {
  it('has a magnifier a screen reader does not hear and a press goes through', () => {
    render(<FilterBox name="pod" value="" onChange={vi.fn()} label="Filter pods" placeholder="Filter" />);
    const field = screen.getByRole('searchbox', { name: 'Filter pods' });
    const glass = document.querySelector('[data-filter-box] svg');
    expect(glass?.getAttribute('aria-hidden')).toBe('true');
    expect(glass?.getAttribute('class')).toContain('pointer-events-none');
    expect(field.getAttribute('placeholder')).toBe('Filter');
  });

  it('says less on a phone, where the longer words would be cut', () => {
    const at = (phone: boolean) => {
      vi.stubGlobal('matchMedia', (query: string) => ({ matches: phone && query.includes('max-width: 639'), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
      const { unmount } = render(<FilterBox name="f" value="" onChange={vi.fn()} label="Filter Pods" placeholder="search all columns" short="search" />);
      const said = screen.getByRole('searchbox', { name: 'Filter Pods' }).getAttribute('placeholder');
      unmount();
      return said;
    };
    expect(at(false)).toBe('search all columns');
    expect(at(true)).toBe('search');
  });

  it('gives what is typed, and says when Enter sends it', () => {
    const onChange = vi.fn();
    const onEnter = vi.fn();
    render(<FilterBox name="pod" value="" onChange={onChange} onEnter={onEnter} label="Find" />);
    const field = screen.getByRole('searchbox', { name: 'Find' });
    fireEvent.change(field, { target: { value: 'api' } });
    expect(onChange.mock.calls).toEqual([['api']]);
    expect(onEnter).not.toHaveBeenCalled();
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(onEnter).toHaveBeenCalledTimes(1);
  });
});
