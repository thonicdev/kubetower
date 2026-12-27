import { fireEvent, render } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it, vi } from 'vitest';

import { Field, type FieldGroup } from './Field';
import type { Level } from './level';

const group = (key: string, level: Level, to?: string): FieldGroup => ({ key, label: key, level, cells: [{ key, level, title: key }], ...(to === undefined ? {} : { to }) });
const groups = [group('a', 'ok'), group('b', 'bad'), group('c', 'ok'), group('d', 'warn')];
const all = (box: HTMLElement) => [...box.querySelectorAll<HTMLElement>('[data-field-group]')];

describe('Field', () => {
  it('puts the worst first', () => {
    const { container } = render(<Field label="All" groups={groups} />);
    expect(all(container).map((e) => e.getAttribute('data-field-group'))).toEqual(['b', 'd', 'a', 'c']);
  });

  it('is one stop for Tab, the arrows inside', () => {
    const { container } = render(<Field label="All" groups={groups} />);
    const cells = all(container);
    expect(cells.map((e) => e.tabIndex)).toEqual([0, -1, -1, -1]);
    cells[0]?.focus();
    fireEvent.keyDown(cells[0] as HTMLElement, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(cells[1]);
    fireEvent.keyDown(cells[1] as HTMLElement, { key: 'ArrowLeft' });
    fireEvent.keyDown(cells[0] as HTMLElement, { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(cells[0]);
  });

  it('leaves the arrows to the browser with a modifier: Alt and Left goes back', () => {
    const { container } = render(<Field label="All" groups={groups} />);
    const first = all(container)[0] as HTMLElement;
    first.focus();
    // `fireEvent` answers false where the page took the key.
    expect(fireEvent.keyDown(first, { key: 'ArrowRight', altKey: true })).toBe(true);
    expect(document.activeElement).toBe(first);
    expect(fireEvent.keyDown(first, { key: 'ArrowRight' })).toBe(false);
  });

  it('picks where it leads nowhere, and is a link where it does', () => {
    const onPick = vi.fn();
    const { container } = render(
      <MemoryRouter>
        <Field label="All" groups={[group('a', 'ok'), group('b', 'ok', '/there')]} onPick={onPick} />
      </MemoryRouter>,
    );
    const [a, b] = all(container);
    fireEvent.click(a as HTMLElement);
    expect(onPick).toHaveBeenCalledWith('a');
    expect(b?.tagName).toBe('A');
    expect(b?.getAttribute('href')).toBe('/there');
  });

  it('names what is wrong even where there is no room for the names', () => {
    const many = Array.from({ length: 60 }, (_, i) => group(`calm-${String(i)}`, 'ok'));
    const { container } = render(<Field label="All" groups={[...many, group('broken', 'bad')]} />);
    const said = all(container).filter((e) => e.querySelector('span') !== null);
    expect(said.map((e) => e.textContent)).toEqual([expect.stringContaining('broken')]);
  });
});
