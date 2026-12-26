import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { StateHead, type Part } from './StateHead';

const PARTS: readonly Part[] = [
  { key: 'healthy', level: 'ok', label: 'Healthy', count: 6 },
  { key: 'switchover', level: 'busy', label: 'Switchover', count: 1 },
  { key: 'degraded', level: 'bad', label: 'Degraded', count: 2 },
  { key: 'failing', level: 'bad', label: 'Failing', count: 0 },
];
const LATE: Part = { key: 'late', level: 'warn', label: 'Backup late', count: 1 };

function draw(over: Partial<Parameters<typeof StateHead>[0]> = {}) {
  const onPick = vi.fn();
  const view = render(<StateHead title="Postgres" noun="clusters" parts={PARTS} extra={[LATE]} picked="" onPick={onPick} {...over} />);
  return { onPick, ...view };
}
const verdict = (c: HTMLElement) => c.querySelector('[data-verdict]')?.textContent;

describe('StateHead', () => {
  it('leads with the worst state over the whole population', () => {
    const { container } = draw();
    expect(verdict(container)).toBe('2degraded/ 9 clusters');
    expect(container.querySelector('[data-verdict]')?.getAttribute('data-verdict')).toBe('bad');
  });

  it('cuts one bar by state, worst first, and leaves out what cuts across it', () => {
    const { container } = draw();
    expect([...container.querySelectorAll('[data-share-of]')].map((e) => e.getAttribute('data-share-of'))).toEqual(['degraded', 'switchover', 'healthy']);
  });

  it('offers a filter for each part there is, and for what cuts across them', () => {
    draw();
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['2Degraded', '1Switchover', '6Healthy', '1Backup late']);
  });

  it('picks a part, and lets go of the one picked', () => {
    const { onPick, rerender } = draw();
    fireEvent.click(screen.getByRole('button', { name: /Degraded/ }));
    expect(onPick).toHaveBeenLastCalledWith('degraded');
    rerender(<StateHead title="Postgres" noun="clusters" parts={PARTS} picked="degraded" onPick={onPick} />);
    const pressed = screen.getByRole('button', { name: /Degraded/ });
    expect(pressed.getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(pressed);
    expect(onPick).toHaveBeenLastCalledWith('');
  });

  it('dims the other parts of the bar for a part, and none for what cuts across them', () => {
    const dim = (c: HTMLElement) => c.querySelectorAll('[data-share-of].opacity-25').length;
    expect(dim(draw({ picked: 'degraded' }).container)).toBe(2);
    expect(dim(draw({ picked: 'late' }).container)).toBe(0);
  });

  it('is reached and pressed with the keyboard alone', () => {
    draw();
    for (const button of screen.getAllByRole('button')) {
      expect(button.tagName).toBe('BUTTON');
      expect(button.tabIndex).toBe(0);
    }
  });

  it('keeps the part picked once it counts nothing: it is the way out of the filter', () => {
    draw({ picked: 'failing' });
    expect(screen.getByRole('button', { name: /Failing/ }).textContent).toBe('0Failing');
  });

  it('counts a list that was cut short as a floor', () => {
    const { container } = draw({ floor: true });
    expect(verdict(container)).toBe('≥ 2degraded/ ≥ 9 clusters');
    expect(screen.getByRole('button', { name: /Healthy/ }).textContent).toBe('≥ 6Healthy');
  });

  it('draws its name and nothing else of an empty population', () => {
    const { container } = draw({ parts: [], extra: [] });
    expect(screen.getByRole('heading', { name: 'Postgres' })).toBeTruthy();
    expect(verdict(container)).toBeUndefined();
    expect(container.querySelector('[data-share]')).toBeNull();
    expect(screen.queryByRole('list')).toBeNull();
  });
});
