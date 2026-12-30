import { act, render, screen } from '@testing-library/react';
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

/** Two rows of two controls, either way. */
function Turned(): React.ReactNode {
  const controls = (name: string) => (
    <>
      <a href={`#${name}`}>{name}</a>
      <button type="button">Open {name}</button>
    </>
  );
  const names = ['one', 'two'];
  return usePhone() ? (
    <PhoneList label="Things">
      {names.map((n) => (
        <PhoneRow key={n} name={controls(n)} data-thing={n} />
      ))}
    </PhoneList>
  ) : (
    <table>
      <tbody>
        {names.map((n) => (
          <tr key={n} data-thing={n}>
            <td>{controls(n)}</td>
          </tr>
        ))}
      </tbody>
    </table>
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

  it('gives the focus back to the same control of the same row when the phone is turned', () => {
    let phone = true;
    const listeners = new Set<() => void>();
    vi.stubGlobal('matchMedia', () => ({
      get matches() {
        return phone;
      },
      addEventListener: (_: string, f: () => void) => listeners.add(f),
      removeEventListener: (_: string, f: () => void) => listeners.delete(f),
    }));
    render(<Turned />);
    const open = (): HTMLElement => screen.getByRole('button', { name: 'Open two' });
    open().focus();
    for (const now of [false, true]) {
      const was = open();
      act(() => {
        phone = now;
        window.dispatchEvent(new Event('resize'));
        for (const f of listeners) f();
      });
      expect(open()).not.toBe(was);
      expect(document.activeElement).toBe(open());
      expect(open().closest(now ? 'li' : 'tr')?.getAttribute('data-thing')).toBe('two');
    }
  });

  it('is the table alone everywhere else', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }));
    render(<Either />);
    expect(screen.queryByRole('table')).not.toBeNull();
    expect(screen.queryByRole('list')).toBeNull();
  });
});
