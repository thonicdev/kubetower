import type { ReactNode } from 'react';

import { focusRing } from '../focus';
import { Mark, ink, rank, type Level } from './level';

export interface Part {
  key: string;
  level: Level;
  label: string;
  count: number;
}

/**
 * The live head of a page: its name, the worst thing it has to say as one
 * large figure, and one bar for the whole population, cut by state. Each part
 * is a filter; `extra` are filters that cut across the states. A count over a
 * list that was cut short is a floor (`≥`).
 */
export function StateHead({
  title,
  parts,
  extra = [],
  picked,
  onPick,
  floor = false,
  noun,
  aside,
}: {
  title: string;
  parts: readonly Part[];
  extra?: readonly Part[];
  picked: string;
  onPick: (key: string) => void;
  floor?: boolean;
  /** What is counted, in the plural: "clusters". */
  noun: string;
  aside?: ReactNode;
}): ReactNode {
  // The part picked stays while it counts nothing: it is the way out of its filter.
  const offered = (p: Part) => p.count > 0 || p.key === picked;
  const chips = [...parts.filter(offered).sort((a, b) => rank(a.level) - rank(b.level)), ...extra.filter(offered)];
  const drawn = parts.filter((p) => p.count > 0).sort((a, b) => rank(a.level) - rank(b.level));
  const total = drawn.reduce((n, p) => n + p.count, 0);
  const lead = drawn[0];
  // A filter that cuts across the states says nothing of the bar: it dims no part.
  const alone = drawn.some((p) => p.key === picked);
  const ge = floor ? '≥ ' : '';
  return (
    <header className="flex flex-col gap-3" data-state-head="">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <h1 className="text-sm font-medium text-muted">{title}</h1>
        {aside}
      </div>
      {lead === undefined ? null : (
        <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1" data-verdict={lead.level}>
          <span className="flex items-center gap-3 text-4xl font-semibold tabular-nums">
            <Mark level={lead.level} size={30} />
            {ge}
            {lead.count}
          </span>
          <span className="text-2xl font-medium">{lead.label.toLowerCase()}</span>
          <span className="text-base text-muted tabular-nums">
            / {ge}
            {total} {noun}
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
              style={{ flex: `${String(p.count)} 1 0`, background: ink(p.level) }}
            />
          ))}
        </div>
      )}
      {chips.length === 0 ? null : (
        <ul className="flex flex-wrap gap-2" aria-label={`Filter the ${noun}`}>
          {chips.map((p) => (
            <li key={p.key}>
              <button
                type="button"
                data-part={p.key}
                aria-pressed={picked === p.key}
                onClick={() => onPick(picked === p.key ? '' : p.key)}
                className={`flex items-center gap-2 rounded-full border px-3 py-1 text-sm pointer-coarse:min-h-11 ${picked === p.key ? 'border-accent bg-panel-2' : 'border-line bg-panel hover:bg-panel-2'} ${focusRing}`}
              >
                <Mark level={p.level} />
                <span className="font-semibold tabular-nums">
                  {ge}
                  {p.count}
                </span>
                <span className="text-muted">{p.label}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </header>
  );
}
