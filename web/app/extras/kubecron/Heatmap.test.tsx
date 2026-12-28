import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { grid, sumDays, type StateFilter } from './calendar';
import { CELL, Heatmap } from './Heatmap';

/** The heatmap by keyboard: one Tab stop, the
 *  arrows inside, and each square named with its counts. */

const day = (d: string, total: number, failed = 0) => ({ day: d, total, succeeded: total - failed, running: 0, failed });

function draw(onPick = vi.fn()) {
  // 2026-10-21 is a Wednesday; 2026-10-13 and before are not recorded.
  const g = grid({
    byDay: sumDays([{ days: [day('2026-10-21', 3, 1), day('2026-10-14', 2)] }]),
    windowDays: 21,
    today: '2026-10-21',
    known: '2026-10-14',
    state: 'all',
  });
  render(<Heatmap grid={g} onPick={onPick} label="Runs per day" />);
  return onPick;
}

describe('the heatmap by keyboard', () => {
  it('holds one Tab stop, on the newest day', () => {
    draw();
    const stops = [...document.querySelectorAll('button')].filter((b) => b.tabIndex === 0);
    expect(stops.map((b) => b.closest('[data-day]')?.getAttribute('data-day'))).toEqual(['2026-10-21']);
    // A day nobody recorded is no button at all.
    expect(document.querySelector('[data-day="2026-10-13"] button')).toBeNull();
  });

  it('names each square with its counts', () => {
    draw();
    expect(screen.getByRole('button', { name: 'Runs of 2026-10-21: 3 runs, 1 failed' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Runs of 2026-10-20: no run' })).toBeTruthy();
  });

  it('moves a day with Up and Down, a week with Left and Right, and stops at what was not recorded', () => {
    const onPick = draw();
    const newest = document.querySelector('[data-day="2026-10-21"] button') as HTMLButtonElement;
    newest.focus();
    fireEvent.keyDown(newest, { key: 'ArrowUp' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe('2026-10-20');
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowLeft' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe('2026-10-20');
    fireEvent.keyDown(document.activeElement as Element, { key: 'Home' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe('2026-10-14');
    fireEvent.keyDown(document.activeElement as Element, { key: 'ArrowRight' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe('2026-10-21');
    // Still one Tab stop, which followed the focus.
    expect([...document.querySelectorAll('button')].filter((b) => b.tabIndex === 0)).toHaveLength(1);
    fireEvent.click(document.activeElement as Element);
    expect(onPick).toHaveBeenCalledWith('2026-10-21');
  });
});

/** The size utilities on each square and each legend swatch, as drawn. */
function drawnSizes(): Set<string> {
  const drawn = [...document.querySelectorAll('[data-day] > *, [data-legend] span.inline-block')];
  return new Set(drawn.flatMap((e) => [...e.classList].filter((c) => /^(size|w|h|aspect|min-w|basis)-/.test(c))));
}

describe('one size, wherever it is drawn', () => {
  const year = (state: StateFilter = 'all') =>
    grid({ byDay: sumDays([{ days: [day('2026-10-21', 9, 2), day('2026-03-02', 1)] }]), windowDays: 367, today: '2026-10-21', known: undefined, state });

  it("draws a year's squares, a quarter's and the legend's swatches at the one size, never stretched to the width", () => {
    render(
      <>
        <Heatmap grid={year()} onPick={vi.fn()} label="The page's year" />
        <Heatmap grid={grid({ byDay: new Map(), windowDays: 90, today: '2026-10-21', known: '2026-10-01', state: 'all' })} label="A CronJob's quarter" />
      </>,
    );
    expect(document.querySelectorAll('[data-day]').length).toBe(367 + 90);
    expect(drawnSizes()).toEqual(new Set([CELL]));
    // Nothing is laid out from the width it is given.
    expect(document.querySelector('[style*="grid-template-columns"]')).toBeNull();
    // And nothing scrolls: in less room it draws fewer weeks.
    expect(document.querySelector('.overflow-x-auto, .overflow-auto')).toBeNull();
  });

  it('draws its legend in the scale its squares are shaded in', () => {
    render(<Heatmap grid={year('failed')} label="Failed runs" />);
    expect(document.querySelector('[data-legend-scale]')?.getAttribute('data-legend-scale')).toBe('failed');
    const swatches = [...document.querySelectorAll('[data-legend-scale] span')].map((e) => e.className);
    expect(swatches.some((c) => c.includes('bg-bad/40'))).toBe(true);
    expect(swatches.some((c) => c.includes('bg-ok'))).toBe(false);
    // The busiest failed day is drawn in a shade the legend shows.
    const busiest = document.querySelector('[data-day="2026-10-21"] > *')?.className ?? '';
    expect(swatches.some((c) => c.split(' ').some((k) => k.startsWith('bg-bad') && busiest.split(' ').includes(k)))).toBe(true);
  });
});

describe('in less room than a year', () => {
  const g = grid({ byDay: sumDays([{ days: [day('2026-10-21', 3)] }]), windowDays: 367, today: '2026-10-21', known: undefined, state: 'all' });
  const days = () => [...document.querySelectorAll('[data-day]')].map((e) => e.getAttribute('data-day') ?? '');
  const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

  // A box of 200 px, whose weeks start at 30 px and are 12 px wide, 15 px apart: 11 fit.
  const room = () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const at = this.hasAttribute('data-week') ? { x: 30 + 15 * [...(this.parentElement?.children ?? [])].indexOf(this), w: 12 } : { x: 0, w: 200 };
      return new DOMRect(at.x, 0, at.w, 12);
    });
  };
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('draws the newest weeks that fit, and goes to the others and back', () => {
    room();
    render(<Heatmap grid={g} onPick={vi.fn()} label="Runs per day" />);
    expect(document.querySelector('[data-heatmap-weeks]')?.getAttribute('data-heatmap-weeks')).toBe('11');
    const newest = days();
    expect(newest.at(-1)).toBe('2026-10-21');
    expect(screen.getByRole('button', { name: 'Later' }).getAttribute('aria-disabled')).toBe('true');
    press('Earlier');
    expect(days().at(-1)).toBe('2026-08-09');
    screen.getByRole('button', { name: 'Earlier' }).focus();
    for (let i = 0; i < 5; i++) press('Earlier');
    expect(days()[0]).toBe(g.weeks.flat().find((c) => c !== null)?.day);
    expect(screen.getByRole('button', { name: 'Earlier' }).getAttribute('aria-disabled')).toBe('true');
    // At the end of the weeks the keyboard is still on the button.
    expect((document.activeElement as HTMLButtonElement).textContent).toBe('Earlier');
    expect((document.activeElement as HTMLButtonElement).disabled).toBe(false);
    for (let i = 0; i < 6; i++) press('Later');
    expect(days()).toEqual(newest);
  });

  it('goes back one step at a time, each month over its own week, and keeps one Tab stop on a week it draws', () => {
    room();
    render(<Heatmap grid={g} onPick={vi.fn()} label="Runs per day" />);
    const months = () => [...document.querySelectorAll('[data-week]')].map((e) => e.textContent);
    /** The names of the weeks on screen, found from their days. */
    const named = () => {
      const from = g.weeks.findIndex((w) => w.some((c) => c?.day === days()[0]));
      return months().map((_, i) => g.months.find((m) => m.week === from + i)?.label ?? '');
    };
    const stops = () => [...document.querySelectorAll<HTMLButtonElement>('[data-day] button')].filter((b) => b.tabIndex === 0);
    (document.querySelector('[data-day="2026-10-21"] button') as HTMLElement).focus();
    const seen = [days()];
    for (let i = 0; i < 3; i++) {
      press('Earlier');
      seen.push(days());
      expect(months()).toEqual(named());
      expect(months().some((m) => m !== '')).toBe(true);
      expect(stops()).toHaveLength(1);
    }
    press('Later');
    expect(days()).toEqual(seen[2]);
    press('Later');
    expect(days()).toEqual(seen[1]);
  });

  it('follows the keyboard to a week that was not drawn', () => {
    room();
    render(<Heatmap grid={g} onPick={vi.fn()} label="Runs per day" />);
    const first = g.weeks.flat().find((c) => c !== null)?.day;
    (document.querySelector('[data-day="2026-10-21"] button') as HTMLElement).focus();
    fireEvent.keyDown(document.activeElement as Element, { key: 'Home' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe(first);
    fireEvent.keyDown(document.activeElement as Element, { key: 'End' });
    expect(document.activeElement?.closest('[data-day]')?.getAttribute('data-day')).toBe('2026-10-21');
    expect([...document.querySelectorAll('[data-day] button')].filter((b) => (b as HTMLButtonElement).tabIndex === 0)).toHaveLength(1);
  });
});
