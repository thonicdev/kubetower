import { useLayoutEffect, useRef, type ReactNode } from 'react';

import { useAsked } from '../components/useAsked';
import { focusRing } from '../focus';
import { ChipLine } from './ChipLine';
import { Mark, SAID, fill, rank, type Level } from './level';

export interface Part {
  key: string;
  level: Level;
  label: string;
  count: number;
}

/** A label inside a sentence: "Not ready" is "not ready", "WAL archiving", "OutOfSync" and "I/O errors" stay as they are. */
const inline = (label: string): string => label.replace(/^\p{Lu}(?=\p{Ll}+(?:[\s-]|$))/u, (first) => first.toLowerCase());

/** What the large figure and the filters say first. A pause is wanted: it comes after what is fine, and never before a warning. */
const LEADS: readonly Level[] = ['bad', 'warn', 'busy', 'unknown', 'ok', 'off'];

/** What the large figure is about: every state as bad as the worst, or the
 *  filter that cuts across them where it is worse than all of them - a failure
 *  or a warning on a healthy population is not good news. One such filter and no
 *  sum: the same one may be in several. */
function leading(drawn: readonly Part[], extra: readonly Part[]): readonly Part[] {
  const place = (p: Part) => LEADS.indexOf(p.level);
  const best = Math.min(...drawn.map(place));
  const across = drawn.length === 0 ? [] : extra.filter((p) => p.count > 0 && (p.level === 'bad' || p.level === 'warn') && place(p) < best).sort((a, b) => place(a) - place(b) || b.count - a.count);
  return across.length > 0 ? across.slice(0, 1) : drawn.filter((p) => place(p) === best);
}

/**
 * The live head of a page: its name, the worst thing it has to say as one
 * large figure (`leading`) and one bar for the whole population, cut by state. Each part is a filter; `extra` are filters that cut across the states. A count over a
 * list that was cut short is a floor (`≥`). A population with nobody in it is a
 * zero, and one that was not read is neither: it has no figure.
 */
export function StateHead({
  title,
  parts: read,
  extra = [],
  picked,
  onPick,
  floor = false,
  noun,
  one = noun,
  aside,
}: {
  title: string;
  /** Null for a population that was not read. */
  parts: readonly Part[] | null;
  extra?: readonly Part[];
  picked: string;
  onPick: (key: string) => void;
  floor?: boolean;
  /** What is counted, in the plural: "clusters". */
  noun: string;
  /** The same for one of them: "cluster". */
  one?: string;
  aside?: ReactNode;
}): ReactNode {
  const parts = read ?? [];
  // A filter from an address that names no part still has to be let go of.
  const stray: readonly Part[] = picked === '' || [...parts, ...extra].some((p) => p.key === picked) ? [] : [{ key: picked, level: 'unknown', label: picked, count: 0 }];
  // The part picked stays while it counts nothing: it is the way out of its filter.
  const offered = (p: Part) => p.count > 0 || p.key === picked;
  // The gravest first, whether a state or what cuts across them.
  const chips = [...[...parts, ...extra].filter(offered).sort((a, b) => LEADS.indexOf(a.level) - LEADS.indexOf(b.level)), ...stray];
  const drawn = parts.filter((p) => p.count > 0).sort((a, b) => rank(a.level) - rank(b.level));
  const total = drawn.reduce((n, p) => n + p.count, 0);
  const lead = leading(drawn, extra);
  const level = lead[0]?.level;
  // A filter that cuts across the states says nothing of the bar: it dims no part.
  const alone = drawn.some((p) => p.key === picked);
  const ge = floor ? '≥ ' : '';

  const ask = useAsked(picked);

  // A chip goes with what it counted, and would take the focus with it: the
  // one that took its place has it then, or the page's name where none is left.
  const head = useRef<HTMLElement>(null);
  const held = useRef<{ key: string; at: number } | null>(null);
  useLayoutEffect(() => {
    const was = held.current;
    if (was === null) return;
    const at = chips.findIndex((p) => p.key === was.key);
    if (at >= 0) {
      was.at = at;
      return;
    }
    held.current = null;
    const left = head.current?.querySelectorAll<HTMLElement>('[data-part]') ?? [];
    (left[Math.min(was.at, left.length - 1)] ?? head.current?.querySelector('h1'))?.focus();
  });
  return (
    <header ref={head} className="flex flex-col gap-3" data-state-head="">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <h1 tabIndex={-1} className={`min-w-0 text-sm font-medium wrap-anywhere text-muted ${focusRing}`}>{title}</h1>
        {aside}
      </div>
      {level === undefined ? (
        <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1" data-verdict={read === null ? 'unread' : 'empty'}>
          <span className="flex items-center gap-3 text-4xl font-semibold tabular-nums">
            {read === null ? <Mark level="unknown" size={30} /> : `${ge}0`}
          </span>
          <span className="min-w-0 text-base wrap-anywhere text-muted">{read === null ? 'Not read' : noun}</span>
        </p>
      ) : (
        <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1" data-verdict={level}>
          <span className="flex items-center gap-3 text-4xl font-semibold tabular-nums">
            <Mark level={level} size={30} label={SAID[level]} />
            {ge}
            {lead.reduce((n, p) => n + p.count, 0)}
          </span>
          <span className="min-w-0 text-2xl font-medium wrap-anywhere">{lead.map((p) => inline(p.label)).join(', ')}</span>
          <span className="min-w-0 text-base wrap-anywhere text-muted tabular-nums">
            / {ge}
            {total} {total === 1 && !floor ? one : noun}
          </span>
        </p>
      )}
      {drawn.length === 0 ? null : (
        <div className="flex h-2.5 w-full gap-0.5" aria-hidden="true" data-share="">
          {drawn.map((p) => (
            <span
              key={p.key}
              className={`h-full min-w-2 rounded-xs transition-opacity ${alone && picked !== p.key ? 'opacity-25' : ''}`}
              data-share-of={p.key}
              style={{ flex: `${String(p.count)} 1 0`, background: fill(p.level) }}
            />
          ))}
        </div>
      )}
      {chips.length === 0 ? null : (
        <ChipLine label={`Filter the ${noun}`} picked={picked}>
          {chips.map((p) => (
            <li key={p.key} className="max-w-full max-sm:max-w-none max-sm:shrink-0">
              <button
                type="button"
                data-part={p.key}
                aria-pressed={picked === p.key}
                onFocus={() => {
                  held.current = { key: p.key, at: chips.indexOf(p) };
                }}
                onBlur={() => {
                  held.current = null;
                }}
                onClick={() => onPick(ask((was) => (was === p.key ? '' : p.key)))}
                className={`flex max-w-full items-center gap-2 rounded-full border px-3 text-left py-1 text-sm pointer-coarse:min-h-11 ${picked === p.key ? 'border-accent bg-panel-2' : 'border-line bg-panel hover:bg-panel-2'} ${focusRing}`}
              >
                <Mark level={p.level} label={SAID[p.level]} />
                <span className="font-semibold tabular-nums">
                  {ge}
                  {p.count}
                </span>
                <span className="min-w-0 wrap-anywhere text-muted max-sm:whitespace-nowrap">{p.label}</span>
              </button>
            </li>
          ))}
        </ChipLine>
      )}
    </header>
  );
}
