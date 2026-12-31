import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { ListHead, type ListPart } from './ListHead';

const PARTS: readonly ListPart[] = [
  { key: 'healthy', level: 'ok', label: 'Healthy', count: 6 },
  { key: 'moving', level: 'busy', label: 'Switchover', count: 1 },
  { key: 'late', level: 'warn', label: 'Backup late', count: 1 },
  { key: 'degraded', level: 'bad', label: 'Degraded', count: 2 },
  { key: 'failing', level: 'bad', label: 'Failing', count: 0 },
];
type Props = Parameters<typeof ListHead>[0];
const head = (over: Partial<Props> = {}) => <ListHead title="Postgres" noun="clusters" one="cluster" total={9} parts={PARTS} {...over} />;
const said = (c: HTMLElement) => [...c.querySelectorAll('[data-total], [data-part]')].map((e) => e.textContent);

describe('ListHead', () => {
  it('counts them all, then what is not calm, the gravest first', () => {
    expect(said(render(head()).container)).toEqual(['9clusters', '2Degraded', '1Backup late', '1Switchover']);
  });

  it.each([
    ['one', { total: 1, calm: 'healthy' }, '1cluster, healthy'],
    ['several', { total: 5, calm: 'healthy' }, '5clusters, all healthy'],
    ['none', { total: 0, calm: 'healthy' }, '0clusters'],
    ['a list cut short, which says nothing of the others', { total: 1, calm: 'healthy', floor: true }, '≥ 1clusters'],
    ['a population that was not read', { total: null }, 'Not read'],
  ])('says %s', (_, over, text) => {
    expect(said(render(head({ parts: [], ...over })).container)).toEqual([text]);
  });

  it('draws a kind among them after what is wrong, with no mark', () => {
    const { container } = render(head({ parts: [{ key: 'valkey', label: 'Valkey', count: 3 }, ...PARTS] }));
    expect(said(container).at(-1)).toBe('3Valkey');
    expect(container.querySelector('[data-part="valkey"] svg')).toBeNull();
    expect(container.querySelector('[data-part="degraded"] svg')).not.toBeNull();
  });

  it('draws the shape of one that is no state, and leaves its word to say it', () => {
    render(head({ parts: [{ key: 'denied', icon: 'lock', label: 'Denied', count: 3 }] }));
    const part = screen.getByRole('button', { name: /^3\s?Denied$/ });
    expect(part.querySelector('use')?.getAttribute('href')).toBe('#i-lock');
    expect(part.querySelector('[data-mark]')).toBeNull();
  });

  it('says with no number what holds for every one', () => {
    expect(said(render(head({ parts: [{ key: 'none', level: 'off', label: 'None backed up', count: 9, all: true }] })).container)).toEqual(['9clusters', 'None backed up']);
  });

  it('filters on a part, lets go of it by a second press and by the total', () => {
    const onPick = vi.fn();
    const { rerender } = render(head({ onPick }));
    fireEvent.click(screen.getByRole('button', { name: /Degraded/ }));
    fireEvent.click(screen.getByRole('button', { name: /Degraded/ }));
    rerender(head({ onPick, picked: 'late' }));
    fireEvent.click(screen.getByRole('button', { name: /clusters/ }));
    expect(onPick.mock.calls).toEqual([['degraded'], [''], ['']]);
  });

  it('keeps the part picked while it counts nothing, and one no part answers to', () => {
    const { container, rerender } = render(head({ picked: 'failing' }));
    expect(said(container)).toContain('0Failing');
    rerender(head({ picked: 'gone' }));
    expect(screen.getByRole('button', { name: /gone/ }).getAttribute('aria-pressed')).toBe('true');
  });

  it('gives the focus of a part that goes to the one that takes its place', () => {
    const { rerender } = render(head());
    screen.getByRole('button', { name: /Degraded/ }).focus();
    rerender(head({ parts: PARTS.filter((p) => p.key !== 'degraded') }));
    expect(document.activeElement?.getAttribute('data-part')).toBe('late');
    rerender(head({ parts: [] }));
    expect(document.activeElement?.tagName).toBe('H1');
  });

  it('gives it to the total where the head has no name of its own', () => {
    const part = { key: 'late', level: 'warn', label: 'Late', count: 1 } as const;
    const { rerender } = render(<ListHead total={3} noun="topics" one="topic" picked="" onPick={() => {}} parts={[part]} />);
    screen.getByRole('button', { name: /Late/ }).focus();
    rerender(<ListHead total={3} noun="topics" one="topic" picked="" onPick={() => {}} parts={[]} />);
    expect(document.activeElement?.getAttribute('data-total')).toBe('3');
  });
});
