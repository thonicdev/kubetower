// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import { ViewChoice } from './ViewChoice';

it('is a named group where one is on, and gives the one pressed', () => {
  const onPick = vi.fn();
  render(
    <ViewChoice
      label="Topics as"
      items={[
        { key: 'map', label: 'Map', disabled: true },
        { key: 'list', label: 'List' },
        { key: 'tree', label: 'Tree' },
      ]}
      value="list"
      onPick={onPick}
    />,
  );
  expect(screen.getByRole('group', { name: 'Topics as' })).toBeTruthy();
  expect(screen.getAllByRole('button').map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'true', 'false']);
  // What cannot be chosen is not pressed.
  fireEvent.click(screen.getByRole('button', { name: 'Map' }));
  expect(onPick).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Tree' }));
  expect(onPick.mock.calls).toEqual([['tree']]);
});
