import { useLayoutEffect, useRef, type ReactNode } from 'react';

import { Icon, type IconName } from '../components/Icon';
import { pageTitle } from '../components/pageTitle';
import { useAsked } from '../components/useAsked';
import { focusRing } from '../focus';
import { Mark, SAID, rank, type Level } from './level';

export interface ListPart {
  key: string;
  /** Without one it is no state: a kind among them, and it has no mark. */
  level?: Level;
  /** For one that is no state: a shape that goes with its word, which says it. */
  icon?: IconName;
  label: string;
  count: number;
  /** This count alone is a floor: some were not read for it. */
  floor?: boolean;
  /** It holds for every one of them: said once, with no number. */
  all?: boolean;
  /** What the word means, on hover. */
  hint?: string;
}

const place = (p: ListPart): number => (p.level === undefined ? 99 : rank(p.level));

/**
 * The head of a list: its name, how many there are, and what is not calm about
 * them, the gravest first, on as many lines as they need. Each part is a
 * filter, and the total lets go of it. What is fine is in the total and has no
 * part of its own, except while an address filters on it. A count over a list
 * cut short is a floor. Within a page that has its name already, it is the same
 * with no title.
 */
export function ListHead({
  title,
  total,
  parts = [],
  picked = '',
  onPick,
  floor = false,
  noun,
  one,
  calm,
}: {
  title?: string;
  /** Null for a population that was not read. */
  total: number | null;
  parts?: readonly ListPart[];
  picked?: string;
  onPick?: (key: string) => void;
  floor?: boolean;
  /** What is counted, in the plural: "clusters". */
  noun: string;
  one: string;
  /** What is true of each of them where nothing is wrong: "healthy". */
  calm?: string | undefined;
}): ReactNode {
  // The part picked stays while it counts nothing: it is the way out of its filter. So does one no part answers to.
  const known = parts.filter((p) => p.key === picked || (p.count > 0 && p.level !== 'ok')).sort((a, b) => place(a) - place(b));
  const chips: readonly ListPart[] = picked === '' || parts.some((p) => p.key === picked) ? known : [...known, { key: picked, level: 'unknown', label: picked, count: 0 }];
  const ge = floor ? '≥ ' : '';
  const single = total === 1 && !floor;
  const ask = useAsked(picked);

  // A chip goes with what it counted, and would take the focus with it: the
  // one that took its place has it then, or the page's name where none is left.
  const head = useRef<HTMLDivElement>(null);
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
    (left[Math.min(was.at, left.length - 1)] ?? head.current?.querySelector('h1') ?? head.current?.querySelector<HTMLElement>('[data-total]'))?.focus();
  });

  const Head = title === undefined ? 'div' : 'header';
  const chip = 'flex min-h-7 max-w-full items-center gap-1.5 rounded-md px-1.5 text-left text-xs pointer-coarse:min-h-11';
  return (
    <Head ref={head} className="flex flex-wrap items-center gap-x-3 gap-y-1" data-list-head="">
      {title === undefined ? null : (
        <h1 tabIndex={-1} className={`${pageTitle} ${focusRing}`}>
          {title}
        </h1>
      )}
      {total === null ? (
        <p className="flex items-center gap-1.5 text-xs text-muted" data-total="unread">
          <Mark level="unknown" size={12} />
          Not read
        </p>
      ) : (
        <ul data-filters="" aria-label={`Filter the ${noun}`} className="flex min-w-0 flex-wrap gap-x-1 sm:gap-x-2">
          <li className="max-w-full">
            <button type="button" data-total={total} aria-pressed={picked === ''} onClick={() => onPick?.(ask(() => ''))} className={`${chip} hover:bg-panel-2 ${focusRing}`}>
              <span className="font-semibold tabular-nums">
                {ge}
                {total}
              </span>
              <span className="min-w-0 wrap-anywhere text-muted">
                {single ? one : noun}
                {calm === undefined || floor || total === 0 ? '' : single ? `, ${calm}` : `, all ${calm}`}
              </span>
            </button>
          </li>
          {chips.map((p) => (
            <li key={p.key} className="max-w-full">
              <button
                type="button"
                data-part={p.key}
                title={p.hint}
                aria-pressed={picked === p.key}
                onFocus={() => {
                  held.current = { key: p.key, at: chips.indexOf(p) };
                }}
                onBlur={() => {
                  held.current = null;
                }}
                onClick={() => onPick?.(ask((was) => (was === p.key ? '' : p.key)))}
                className={`${chip} ${picked === p.key ? 'bg-panel-2 ring-1 ring-accent ring-inset' : 'hover:bg-panel-2'} ${focusRing}`}
              >
                {p.level === undefined ? null : <Mark level={p.level} size={11} label={SAID[p.level]} />}
                {p.level !== undefined || p.icon === undefined ? null : <Icon name={p.icon} className="text-muted" />}
                {p.all === true ? null : (
                  <span className="font-semibold tabular-nums">
                    {p.floor === true ? '≥ ' : ge}
                    {p.count}
                  </span>
                )}
                <span className="min-w-0 wrap-anywhere text-muted">{p.label}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Head>
  );
}
