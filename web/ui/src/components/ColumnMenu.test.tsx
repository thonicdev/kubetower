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
