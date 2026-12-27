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

  it('undoes the first press with a second made before the filter is drawn', () => {
    const { onPick } = draw();
    const chip = screen.getByRole('button', { name: /Degraded/ });
    fireEvent.click(chip);
    fireEvent.click(chip);
    fireEvent.click(chip);
    expect(onPick.mock.calls).toEqual([['degraded'], [''], ['degraded']]);
  });

  it('goes by what is drawn once an ask has come to nothing', () => {
    const { onPick, rerender } = draw();
    const chip = screen.getByRole('button', { name: /Degraded/ });
    fireEvent.click(chip);
    // Something else replaced it: drawn again, with no filter.
    rerender(<StateHead title="Postgres" noun="clusters" parts={PARTS} extra={[LATE]} picked="" onPick={onPick} />);
    fireEvent.click(chip);
    expect(onPick.mock.calls).toEqual([['degraded'], ['degraded']]);
  });

  it('starts again from the filter the address gives', () => {
    const { onPick, rerender } = draw({ picked: 'degraded' });
    rerender(<StateHead title="Postgres" noun="clusters" parts={PARTS} extra={[LATE]} picked="" onPick={onPick} />);
    fireEvent.click(screen.getByRole('button', { name: /Degraded/ }));
    expect(onPick.mock.calls).toEqual([['degraded']]);
  });

  it('leads with a warning before what is fine or paused, and with what is fine before a pause', () => {
    const [ready, paused, down]: readonly [Part, Part, Part] = [
      { key: 'ready', level: 'ok', label: 'Ready', count: 40 },
      { key: 'paused', level: 'off', label: 'Paused', count: 1 },
      { key: 'down', level: 'bad', label: 'Not ready', count: 1 },
    ];
    const warned: Part = { key: 'warnings', level: 'warn', label: 'Warnings', count: 41 };
    const broken: Part = { key: 'archive', level: 'bad', label: 'Archive failing', count: 2 };
    const said = (parts: readonly Part[], extra: readonly Part[]) => {
      const { container } = draw({ parts, extra });
      return [verdict(container), container.querySelector('[data-verdict]')?.getAttribute('data-verdict')];
    };
    expect(said([ready, paused], [warned])).toEqual(['41warnings/ 41 clusters', 'warn']);
    expect(said([ready, paused], [{ ...warned, count: 0 }])).toEqual(['40ready/ 41 clusters', 'ok']);
    expect(said([paused], [])).toEqual(['1paused/ 1 clusters', 'off']);
    expect(said([ready, paused, down], [warned])).toEqual(['1not ready/ 42 clusters', 'bad']);
    expect(said([ready, paused], [warned, broken])).toEqual(['2archive failing/ 41 clusters', 'bad']);
    // A filter that is neither says nothing of how it goes.
    expect(said([ready], [{ key: 'none', level: 'off', label: 'Not backed up', count: 9 }])).toEqual(['40ready/ 40 clusters', 'ok']);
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

  it.each([
    ['Not ready', 'not ready'],
    ['I/O errors', 'I/O errors'],
    ['N/A', 'N/A'],
    ['WAL', 'WAL'],
  ])('says %s as %s in its sentence', (label, said) => {
    expect(verdict(draw({ parts: [{ key: 'one', level: 'bad', label, count: 2 }] }).container)).toBe(`2${said}/ 2 clusters`);
  });

  it('counts one in the singular, and never a floor of one', () => {
    const parts: readonly Part[] = [{ key: 'healthy', level: 'ok', label: 'Healthy', count: 1 }];
    expect(verdict(draw({ parts, extra: [], one: 'cluster' }).container)).toBe('1healthy/ 1 cluster');
    expect(verdict(draw({ parts, extra: [], one: 'cluster', floor: true }).container)).toBe('≥ 1healthy/ ≥ 1 clusters');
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
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['2Degraded', '1Backup late', '1Switchover', '6Healthy']);
  });

  it('offers the gravest filters first, those of one level as they are given', () => {
    draw({
      parts: [...PARTS.filter((p) => p.count > 0), { key: 'paused', level: 'off', label: 'Paused', count: 1 }],
      extra: [{ key: 'archive', level: 'bad', label: 'Archive failing', count: 1 }, { key: 'backup', level: 'bad', label: 'Backup failed', count: 5 }, LATE],
    });
    expect(screen.getAllByRole('button').map((b) => b.getAttribute('data-part'))).toEqual(['degraded', 'archive', 'backup', 'late', 'switchover', 'healthy', 'paused']);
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

  it('says a population with nobody in it is a zero, and one that was not read is not', () => {
    const empty = draw({ parts: [], extra: [] }).container;
    expect(screen.getByRole('heading', { name: 'Postgres' })).toBeTruthy();
    expect(verdict(empty)).toBe('0clusters');
    expect(verdict(draw({ parts: [], extra: [], floor: true }).container)).toBe('≥ 0clusters');
    const unread = draw({ parts: null, extra: [] }).container;
    expect(verdict(unread)).toBe('Not read');
    expect(unread.querySelector('[data-mark="unknown"]')).not.toBeNull();
    for (const each of [empty, unread]) {
      expect(each.querySelector('[data-share]')).toBeNull();
      expect(each.querySelector('ul')).toBeNull();
    }
  });

  it.each([
    ['a population', PARTS],
    ['nobody', []],
    ['one that was not read', null],
  ])('lets go of a filter that names no part, over %s', (_, parts) => {
    const { onPick } = draw({ parts, extra: [], picked: 'gone' });
    const chip = screen.getByRole('button', { name: /gone/ });
    expect(chip.getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(chip);
    expect(onPick).toHaveBeenLastCalledWith('');
  });
});
