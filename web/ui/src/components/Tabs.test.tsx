// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { Tabs, tabPanel } from './Tabs';

const TABS = [
  { key: 'topics', label: 'Topics', count: 1200 },
  { key: 'groups', label: 'Groups' },
  { key: 'some', label: 'Some', count: '≥ 20' },
] as const;

const draw = (value: 'topics' | 'groups' | 'some', onPick = vi.fn()) => {
  render(
    <>
      <Tabs id="k" label="This cluster" tabs={TABS} value={value} onPick={onPick}>
        <span>beside</span>
      </Tabs>
      <div {...tabPanel('k', value)}>inside</div>
    </>,
  );
  return onPick;
};

describe('Tabs', () => {
  it('is a named list of tabs, with the open one and the panel it controls', () => {
    draw('groups');
    const row = screen.getByRole('tablist', { name: 'This cluster' });
    expect([...row.children].map((t) => t.getAttribute('aria-selected'))).toEqual(['false', 'true', 'false']);
    const open = screen.getByRole('tab', { name: 'Groups', selected: true });
    const panel = screen.getByRole('tabpanel', { name: 'Groups' });
    expect(open.getAttribute('aria-controls')).toBe(panel.id);
    // The others' panels are not on the page.
    expect(row.querySelectorAll('[aria-controls]')).toHaveLength(1);
  });

  it('says how many are under a tab, and nothing where it is not known', () => {
    draw('topics');
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Topics 1,200', 'Groups', 'Some ≥ 20']);
  });

  it('asks for the tab pressed', () => {
    const onPick = draw('topics');
    fireEvent.click(screen.getByRole('tab', { name: 'Groups' }));
    expect(onPick.mock.calls).toEqual([['groups']]);
  });

  it('keeps what stands beside the tabs out of their list', () => {
    draw('topics');
    expect(screen.getByRole('tablist').textContent).not.toContain('beside');
    expect(screen.getByText('beside')).toBeTruthy();
  });
});
