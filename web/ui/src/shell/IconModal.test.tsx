import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';

import { IconModal } from './IconModal';
import { DEFAULT_ICON_STYLE } from './iconRecipe';

it('ends with the way back, which saves nothing, then Save', () => {
  const [onSave, onClose] = [vi.fn(), vi.fn()];
  render(<IconModal context="prod" label="prod" initial={{ v: 1, style: DEFAULT_ICON_STYLE, seed: 'prod' }} pending={false} error={undefined} onSave={onSave} onClose={onClose} />);
  const foot = screen.getByRole('dialog').querySelector<HTMLElement>('[data-dialog-foot]');
  if (foot === null) throw new Error('the dialog has no foot');
  expect(within(foot).getAllByRole('button').map((b) => b.textContent)).toEqual(['Cancel', 'Save']);
  fireEvent.click(within(foot).getByRole('button', { name: 'Cancel' }));
  expect(onClose).toHaveBeenCalledOnce();
  expect(onSave).not.toHaveBeenCalled();
});
