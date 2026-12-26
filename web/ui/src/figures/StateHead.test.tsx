import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { fill, ink, LEVELS } from './level';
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

  it('counts everything in the worst state, under each of its names as they are written', () => {
    const failing: readonly Part[] = [
      { key: 'sync', level: 'bad', label: 'Out of sync', count: 3 },
      { key: 'wal', level: 'bad', label: 'WAL archiving failing', count: 40 },
      { key: 'argo', level: 'bad', label: 'OutOfSync', count: 1 },
      { key: 'fine', level: 'ok', label: 'Healthy', count: 6 },
    ];
    expect(verdict(draw({ parts: failing }).container)).toBe('44out of sync, WAL archiving failing, OutOfSync/ 50 clusters');
  });

  it('counts one in the singular, and never a floor of one', () => {
    const parts: readonly Part[] = [{ key: 'healthy', level: 'ok', label: 'Healthy', count: 1 }];
    expect(verdict(draw({ parts, one: 'cluster' }).container)).toBe('1healthy/ 1 cluster');
    expect(verdict(draw({ parts, one: 'cluster', floor: true }).container)).toBe('≥ 1healthy/ ≥ 1 clusters');
  });

  it('draws each part of the bar in its own state', () => {
    const parts = LEVELS.map((level): Part => ({ key: level, level, label: level, count: 1 }));
    const { container } = draw({ parts, extra: [] });
    const drawn = [...container.querySelectorAll<HTMLElement>('[data-share-of]')].map((e) => e.getAttribute('style'));
    expect(new Set(drawn).size).toBe(LEVELS.length);
    LEVELS.forEach((level, i) => expect(drawn[i]).toContain(level === 'unknown' ? 'repeating-linear-gradient' : ink(level)));
    expect(fill('unknown')).not.toBe(fill('off'));
  });

  it('says the state of each part aloud, and not by its shape alone', () => {
    draw();
    expect(screen.getByRole('button', { name: /^Failure\s*2\s*Degraded$/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: /^Fine\s*6\s*Healthy$/ })).toBeTruthy();
  });

  it('gives the focus of a chip that goes to the one in its place, and to the name when none is left', () => {
    const head = (parts: readonly Part[], picked: string) => <StateHead title="Postgres" noun="clusters" parts={parts} picked={picked} onPick={() => {}} />;
    const { rerender } = render(head(PARTS, 'failing'));
    screen.getByRole('button', { name: /Failing/ }).focus();
    rerender(head(PARTS, ''));
    expect(document.activeElement?.textContent).toBe('1Switchover');
    rerender(head([], ''));
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Postgres' }));
  });

  it('takes no focus it did not have', () => {
    const { rerender } = draw({ picked: 'failing' });
    rerender(<StateHead title="Postgres" noun="clusters" parts={PARTS} picked="" onPick={() => {}} />);
    expect(document.activeElement).toBe(document.body);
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
