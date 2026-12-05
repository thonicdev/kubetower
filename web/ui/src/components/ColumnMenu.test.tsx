import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { installKeyboardStack, resetKeyboardStack } from '../keyboard/stack';
import { ColumnMenu } from './ColumnMenu';

/**
 * The Columns menu with every kind of column (#232): the kind's own, a custom
 * one (a field, with its path on hover and a ×) and an extension's, grouped
 * under Extra with the extension it comes from. Every one is renamed from the
 * pencil, and a renamed one offers its own name back.
 */

interface Col {
  key: string;
  label: string;
  visible: boolean;
  order: number;
  original?: string;
  path?: string;
  origin?: string;
  lockedNote?: string;
}

const COLUMNS: Col[] = [
  { key: 'name-0', label: 'Name', visible: true, order: 0, lockedNote: 'always shown' },
  { key: 'ready-2', label: 'Ready', visible: true, order: 1 },
  { key: 'image-5', label: 'Images', visible: false, order: 2, original: 'Image' },
  {
    key: 'f:value:.spec.template.spec.containers[*].imagePullPolicy',
    label: 'Pull policy',
    visible: true,
    order: 3,
    path: '.spec.template.spec.containers[*].imagePullPolicy',
  },
  { key: 'age-6', label: 'Age', visible: true, order: 5 },
  { key: 'x.events.warnings', label: 'Warnings', visible: true, order: 4, original: 'Events', origin: 'Event Intelligence' },
];

let release: () => void = () => undefined;
beforeEach(() => {
  release = installKeyboardStack();
});
afterEach(() => {
  cleanup();
  release();
  resetKeyboardStack();
});

function mount(over: Partial<Parameters<typeof ColumnMenu<Col>>[0]> = {}) {
  const calls = { show: vi.fn(), rename: vi.fn(), remove: vi.fn(), add: vi.fn() };
  render(
    <ColumnMenu
      columns={COLUMNS}
      labelOf={(column) => column.label}
      onShow={calls.show}
      onRename={calls.rename}
      onRemove={calls.remove}
      onAdd={calls.add}
      pathOf={(column) => column.path}
      originalOf={(column) => column.original}
      extraOf={(column) => (column.origin === undefined ? undefined : { origin: column.origin, icon: 'extra' })}
      {...over}
    />,
  );
  fireEvent.click(screen.getByRole('button', { name: 'Columns' }));
  return calls;
}

function rowOf(key: string): HTMLElement {
  const found = document.querySelector(`[data-column="${key}"]`);
  if (!(found instanceof HTMLElement)) throw new Error(`no row ${key}`);
  return found;
}

describe('the Columns menu with custom and extension columns', () => {
  it('lists an extension’s column under Extra, with where it comes from', () => {
    mount();
    const extra = document.querySelector('[data-extra-columns]');
    expect(extra?.textContent).toContain('Extra');
    expect(within(extra as HTMLElement).getByText('Warnings')).toBeTruthy();
    expect(within(extra as HTMLElement).getByText('Event Intelligence')).toBeTruthy();
    // And nowhere else: the own list does not hold it.
    const own = document.querySelector('[data-column-menu] > ul') as HTMLElement;
    expect(within(own).queryByText('Warnings')).toBeNull();
    expect([...own.querySelectorAll('[data-column]')].map((li) => li.getAttribute('data-column'))).toEqual([
      'name-0',
      'ready-2',
      'image-5',
      'f:value:.spec.template.spec.containers[*].imagePullPolicy',
      'age-6',
    ]);
  });

  it('shows and hides an extension’s column like any other', () => {
    const calls = mount();
    fireEvent.click(within(rowOf('x.events.warnings')).getByRole('checkbox', { name: 'Warnings' }));
    expect(calls.show).toHaveBeenCalledWith('x.events.warnings', false);
  });

  it('renames on Enter, from a pencil on every row', () => {
    const calls = mount();
    expect(document.querySelectorAll('[data-rename]')).toHaveLength(COLUMNS.length);
    fireEvent.click(within(rowOf('ready-2')).getByRole('button', { name: 'Rename Ready' }));
    const field = screen.getByRole('textbox', { name: 'Rename Ready' });
    expect((field as HTMLInputElement).value).toBe('Ready');
    fireEvent.change(field, { target: { value: '  Up  ' } });
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(calls.rename).toHaveBeenCalledTimes(1);
    expect(calls.rename).toHaveBeenCalledWith('ready-2', 'Up');
    expect(screen.queryByRole('textbox', { name: 'Rename Ready' })).toBeNull();
  });

  it('renames on leaving the field, and an empty name is the column’s own', () => {
    const calls = mount();
    fireEvent.click(within(rowOf('x.events.warnings')).getByRole('button', { name: 'Rename Warnings' }));
    const field = screen.getByRole('textbox', { name: 'Rename Warnings' });
    fireEvent.change(field, { target: { value: '   ' } });
    fireEvent.blur(field);
    expect(calls.rename).toHaveBeenCalledWith('x.events.warnings', undefined);
  });

  it('keeps the name when Escape leaves the field, and the menu open', () => {
    const calls = mount();
    fireEvent.click(within(rowOf('ready-2')).getByRole('button', { name: 'Rename Ready' }));
    const field = screen.getByRole('textbox', { name: 'Rename Ready' });
    fireEvent.change(field, { target: { value: 'Typed' } });
    fireEvent.keyDown(field, { key: 'Escape' });
    fireEvent.blur(field);
    expect(calls.rename).not.toHaveBeenCalled();
    expect(document.querySelector('[data-column-menu]')).not.toBeNull();
  });

  it('offers a renamed column’s own name back, and not a custom one’s', () => {
    const calls = mount();
    const back = within(rowOf('x.events.warnings')).getByRole('button', { name: 'Back to Events' });
    expect(back.textContent).toBe('Events');
    fireEvent.click(back);
    expect(calls.rename).toHaveBeenCalledWith('x.events.warnings', undefined);
    expect(within(rowOf('image-5')).getByRole('button', { name: 'Back to Image' })).toBeTruthy();
    expect(within(rowOf('ready-2')).queryByRole('button', { name: /^Back to/ })).toBeNull();
    expect(
      within(rowOf('f:value:.spec.template.spec.containers[*].imagePullPolicy')).queryByRole('button', { name: /^Back to/ }),
    ).toBeNull();
  });

  it('removes a custom column with its ×, and carries its path on hover', () => {
    const calls = mount();
    const custom = rowOf('f:value:.spec.template.spec.containers[*].imagePullPolicy');
    expect(within(custom).getByText('Pull policy').getAttribute('title')).toBe(
      '.spec.template.spec.containers[*].imagePullPolicy',
    );
    fireEvent.click(within(custom).getByRole('button', { name: 'Remove Pull policy' }));
    expect(calls.remove).toHaveBeenCalledWith('f:value:.spec.template.spec.containers[*].imagePullPolicy');
    // Only a custom column has one.
    expect(document.querySelectorAll('[data-column] button[aria-label^="Remove"]')).toHaveLength(1);
  });

  it('opens the picker from its foot, closing the menu', () => {
    const calls = mount();
    fireEvent.click(screen.getByRole('button', { name: /Add column/ }));
    expect(calls.add).toHaveBeenCalledTimes(1);
    expect(document.querySelector('[data-column-menu]')).toBeNull();
  });

  it('draws none of it where a list offers none', () => {
    mount({ onRename: undefined, onRemove: undefined, onAdd: undefined, extraOf: undefined });
    expect(document.querySelectorAll('[data-rename]')).toHaveLength(0);
    expect(document.querySelector('[data-add-column]')).toBeNull();
    expect(document.querySelector('[data-extra-columns]')).toBeNull();
  });
});

describe('Reset at the foot of the Columns menu', () => {
  it('says nothing about an arrangement on a table nobody has arranged', () => {
    // The negative first: a marker drawn always is furniture on every table,
    // for a remedy most of them never need.
    mount({ onReset: vi.fn(), arranged: false });
    expect(screen.queryByRole('button', { name: 'Reset columns' })).toBeNull();
    expect(screen.queryByTestId('table-arranged')).toBeNull();
    expect(screen.getByRole('button', { name: 'Columns' }).getAttribute('aria-describedby')).toBeNull();
  });

  it('offers nothing where a list cannot put its columns back', () => {
    mount({ arranged: true });
    expect(screen.queryByRole('button', { name: 'Reset columns' })).toBeNull();
    expect(screen.queryByTestId('table-arranged')).toBeNull();
  });

  it('marks Columns on an arranged table, in a dot and in words, with the name unchanged', () => {
    mount({ onReset: vi.fn(), arranged: true });
    expect(screen.getByTestId('table-arranged')).toBeTruthy();
    // Found by the same name in both states: the state is a description.
    const trigger = screen.getByRole('button', { name: 'Columns' });
    const describedBy = trigger.getAttribute('aria-describedby');
    expect(document.getElementById(describedBy ?? '')?.textContent).toBe('this table is arranged');
  });

  it('is the last item, under a rule, and says what it forgets before the click', () => {
    mount({ onReset: vi.fn(), arranged: true });
    const menu = document.querySelector('[data-column-menu]');
    const reset = screen.getByRole('button', { name: 'Reset columns' });
    const items = menu?.querySelectorAll('button') ?? [];
    expect(items[items.length - 1]).toBe(reset);
    expect(reset.parentElement?.className).toContain('border-t');
    // Below Add column…, which keeps its place.
    const add = document.querySelector('[data-add-column]');
    expect((add?.compareDocumentPosition(reset) ?? 0) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(reset.getAttribute('title')).toBe(
      "Forget this table's column widths, its column order and which columns are hidden",
    );
  });

  it('resets once, with no argument, and closes the menu so the answer is read on the table', () => {
    const onReset = vi.fn();
    mount({ onReset, arranged: true });
    fireEvent.click(screen.getByRole('button', { name: 'Reset columns' }));
    expect(onReset).toHaveBeenCalledTimes(1);
    expect(onReset).toHaveBeenCalledWith();
    expect(document.querySelector('[data-column-menu]')).toBeNull();
    // The focus is back on Columns, not lost to the body with the item.
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Columns' }));
  });
});

describe('the focus after an item that closes the menu', () => {
  it('is on Columns when the field picker opens, so the dialog gives it back there', () => {
    const calls = mount();
    const trigger = screen.getByRole('button', { name: 'Columns' });
    let focused: Element | null = null;
    calls.add.mockImplementation(() => {
      focused = document.activeElement;
    });
    fireEvent.click(document.querySelector('[data-add-column]') as Element);
    expect(calls.add).toHaveBeenCalledTimes(1);
    expect(focused).toBe(trigger);
  });
});
