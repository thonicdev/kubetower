import { act, render, screen } from '@testing-library/react';
import { useRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PhoneList, PhoneRow, usePhone } from './PhoneList';

afterEach(() => {
  vi.unstubAllGlobals();
});

function Either(): React.ReactNode {
  return usePhone(useRef(null)) ? (
    <PhoneList label="Things">
      <PhoneRow rowKey="one" name="one" end="2" data-thing="one">
        <span>more</span>
      </PhoneRow>
      <PhoneRow rowKey="two" name="two" />
    </PhoneList>
  ) : (
    <table />
  );
}

/** Three rows that say the same of themselves, each with a link, a button and a field, beside a filter;
 *  and a list before them whose rows have the same keys. */
function Turned(): React.ReactNode {
  const list = useRef<HTMLDivElement>(null);
  const phone = usePhone(list);
  const names = ['one', 'two', 'three'];
  const controls = (name: string) => (
    <>
      <a href={`#${name}`}>{name}</a>
      <button type="button">Open {name}</button>
      <input aria-label={`Note of ${name}`} />
    </>
  );
  return (
    <>
      <input aria-label="Filter" />
      <ul>
        {names.map((n) => (
          <li key={n} data-row-key={n}>
            <a href="#other">{n}</a>
          </li>
        ))}
      </ul>
      <div ref={list}>
        {phone ? (
          <PhoneList label="Things">
            {names.map((n) => (
              <PhoneRow key={n} rowKey={n} name={controls(n)} data-verdict="fail" />
            ))}
          </PhoneList>
        ) : (
          <table>
            <tbody>
              {names.map((n) => (
                <tr key={n} data-verdict="fail" data-row-key={n}>
                  <td>{controls(n)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
}

/** Draws it on a phone; what it returns turns the phone. */
function turnable(): (phone: boolean) => void {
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
  return (now) =>
    act(() => {
      phone = now;
      window.dispatchEvent(new Event('resize'));
      for (const f of listeners) f();
    });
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

  it.each([
    ['link', () => screen.getAllByRole('link', { name: 'two' })[1]],
    ['button', () => screen.getByRole('button', { name: 'Open two' })],
    ['field', () => screen.getByRole('textbox', { name: 'Note of two' })],
  ])('gives the focus back to the same %s of the same row when the phone is turned', (_, control) => {
    const turn = turnable();
    control()?.focus();
    for (const now of [false, true]) {
      const was = control();
      turn(now);
      expect(control()).not.toBe(was);
      expect(document.activeElement).toBe(control());
      expect(control()?.closest(now ? 'li' : 'tr')?.getAttribute('data-row-key')).toBe('two');
    }
  });

  it('lets go of a control the person has left, for another or for none', async () => {
    const turn = turnable();
    const filter = screen.getByRole('textbox', { name: 'Filter' });
    screen.getByRole('button', { name: 'Open two' }).focus();
    window.dispatchEvent(new Event('resize'));
    filter.focus();
    turn(false);
    expect(document.activeElement).toBe(filter);
    const open = screen.getByRole('button', { name: 'Open two' });
    open.focus();
    open.blur();
    await Promise.resolve();
    turn(true);
    expect(document.activeElement).toBe(document.body);
  });

  it('is the table alone everywhere else', () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }));
    render(<Either />);
    expect(screen.queryByRole('table')).not.toBeNull();
    expect(screen.queryByRole('list')).toBeNull();
  });
});
