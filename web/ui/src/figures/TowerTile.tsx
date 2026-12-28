import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { focusRing } from '../focus';
import { Mark, ink, rank, shade, type Level } from './level';

/** The plates a tower of 36 px still tells apart. */
export const MAX_PLATES = 5;

/** A small tower: a plate for each member, the first at the top. Of more than
 *  it can hold, the first stays and those in the worst state are drawn. */
export function Tower({ plates, old = false }: { plates: readonly Level[]; old?: boolean }): ReactNode {
  const [first = 'off', ...others] = plates;
  const shown = [first, ...(plates.length > MAX_PLATES ? [...others].sort((a, b) => rank(a) - rank(b)).slice(0, MAX_PLATES - 1) : others)];
  const [thick, gap] = shown.length <= 3 ? [6, 3] : [4, 2];
  const high = 16 + shown.length * (thick + gap) - gap;
  return (
    <svg aria-hidden="true" data-tower={shown.length} data-old={old ? '' : undefined} viewBox={`0 ${String((high - 42) / 2)} 48 42`} width={36} height={31.5} className={`shrink-0 ${old ? 'opacity-60 grayscale' : ''}`}>
      {shown.map((level, i) => ({ level, y: i * (thick + gap) })).reverse().map(({ level, y }) => {
        const outline = level === 'off' || level === 'unknown' ? { fill: 'var(--color-panel)', stroke: ink(level), strokeWidth: 1.5, strokeDasharray: '3 2' } : undefined;
        const side = (share: number) => outline ?? { fill: shade(ink(level), share, '#000') };
        const at = (x: number, dy: number) => `${String(x)} ${String(y + dy)}`;
        return (
          <g key={y} strokeLinejoin="round" data-plate={level}>
            <path d={`M${at(4, 8)} L${at(24, 16)} L${at(24, 16 + thick)} L${at(4, 8 + thick)} Z`} {...side(78)} />
            <path d={`M${at(44, 8)} L${at(24, 16)} L${at(24, 16 + thick)} L${at(44, 8 + thick)} Z`} {...side(52)} />
            <path d={`M${at(24, 0)} L${at(44, 8)} L${at(24, 16)} L${at(4, 8)} Z`} {...(outline ?? { fill: ink(level), stroke: 'var(--color-panel)', strokeWidth: 0.8 })} />
          </g>
        );
      })}
    </svg>
  );
}

/** One thing that is off: its word, and what was answered about it. */
export interface Trouble {
  level: Level;
  word: string;
  more?: string | undefined;
}

export interface TileFact {
  key: string;
  text: string;
  title?: string | undefined;
  /** Drawn as text and not as an aside. */
  strong?: boolean;
}

/** A message past this is cut on the tile, and whole in its tooltip. */
const LONG = 90;
const short = (text: string): string => (text.length > LONG ? `${text.slice(0, LONG).trimEnd()}…` : text);

/**
 * One of a list, small: its drawing, its name, what is wrong with it if
 * anything is, and a line of facts. Every trouble is named, the worst with what
 * was answered about it: none is cut. With nothing to open it is no link.
 * `corner` is a control of its own, beside the tile's link and never in it.
 */
export function TowerTile({ to, name, sub, drawing, troubles, facts, title, corner }: { to?: string | undefined; name: string; sub: string; drawing: ReactNode; troubles: readonly Trouble[]; facts: readonly TileFact[]; title: string; corner?: ReactNode }): ReactNode {
  const [first, ...rest] = [...troubles].sort((a, b) => rank(a.level) - rank(b.level));
  const box = 'flex h-full flex-col gap-2 rounded-lg border border-line bg-panel p-3';
  const inside = (
    <>
      <span className="flex items-center gap-2.5">
        {drawing}
        <span className={`min-w-0 flex-1 ${corner === undefined ? '' : 'pr-6'}`}>
          {/* The control takes room from the name, which then goes on two lines before it is cut. */}
          <span className={`text-sm leading-5 font-semibold ${corner === undefined ? 'block max-sm:wrap-anywhere sm:truncate' : 'wrap-anywhere max-sm:block sm:line-clamp-2'}`}>{name}</span>
          <span className="block text-2xs leading-3.5 max-sm:wrap-anywhere sm:truncate text-muted">{sub}</span>
        </span>
      </span>
      {first === undefined ? null : (
        <span className="flex min-w-0 items-start gap-1.5 text-xs leading-4" data-troubles={troubles.length}>
          <span className="flex h-4 shrink-0 items-center">
            <Mark level={first.level} size={12} />
          </span>
          <span className="min-w-0 wrap-anywhere">
            <span className="font-semibold">{short(first.word)}</span>
            <span className="text-muted">
              {first.more === undefined || first.more === '' ? '' : ` · ${short(first.more)}`}
              {rest.map((t) => ` · ${short(t.word)}`).join('')}
            </span>
          </span>
        </span>
      )}
      <span className="mt-auto flex flex-wrap gap-x-3 text-xs text-muted tabular-nums" data-facts="">
        {facts.map((f) => (
          <span key={f.key} title={f.title} className={`min-w-0 wrap-anywhere ${f.strong === true ? 'text-fg' : ''}`}>
            {f.text}
          </span>
        ))}
      </span>
    </>
  );
  const tile = to === undefined ? (
    <div title={title} className={box}>
      {inside}
    </div>
  ) : (
    <Link to={to} title={title} className={`${box} hover:bg-panel-2 ${focusRing}`}>
      {inside}
    </Link>
  );
  return corner === undefined ? (
    tile
  ) : (
    <div className="relative h-full">
      {tile}
      <span className="absolute top-1.5 right-1.5 flex">{corner}</span>
    </div>
  );
}

/** As many tiles in a line as fit, all of one width: one on a phone, four from 1280 px. */
export const TILES = 'grid grid-cols-[repeat(auto-fill,minmax(min(100%,calc(var(--spacing)*56)),1fr))] gap-3';
