import type { ReactNode } from 'react';

import { focusRingFlush } from '../focus';

export interface TabItem<T extends string> {
  key: T;
  label: string;
  /** How many are under it: a number, or words such as "≥ 20". */
  count?: number | string | undefined;
}

/** What a panel is given to be the one its tab controls. `id` is its row's. */
export function tabPanel(id: string, key: string): { role: 'tabpanel'; id: string; 'aria-labelledby': string } {
  return { role: 'tabpanel', id: `${id}-panel-${key}`, 'aria-labelledby': `${id}-tab-${key}` };
}

const whole = new Intl.NumberFormat('en-US');

/**
 * The one row of tabs: a line under the row, a thicker one under the open tab.
 *
 * The tabs go on to a second line where one is too short: none is cut, and the
 * row never scrolls. A finger's 44 px are past the drawing, above and below
 * each tab, and the lines stand 12 px apart so that no two areas meet. The row
 * is over its panel, which would take the lower part.
 *
 * Its panel takes `tabPanel` with the same `id`.
 */
export function Tabs<T extends string>({
  id,
  label,
  tabs,
  value,
  onPick,
  children,
  className = '',
}: {
  /** One per row on a page: the ids of its tabs and panels start with it. */
  id: string;
  /** What the row is, to a screen reader. */
  label: string;
  tabs: readonly TabItem<T>[];
  value: T;
  onPick: (key: T) => void;
  /** After the tabs, over the same line. */
  children?: ReactNode;
  className?: string;
}): ReactNode {
  return (
    <div className={`flex flex-wrap items-center gap-x-2 border-b border-line ${className}`} data-tabs="">
      <div role="tablist" aria-label={label} className="relative z-1 flex max-w-full min-w-0 flex-wrap md:gap-x-1 pointer-coarse:gap-y-3">
        {tabs.map((t) => {
          const on = value === t.key;
          return (
            <button
              key={t.key}
              type="button"
              role="tab"
              id={`${id}-tab-${t.key}`}
              aria-selected={on}
              // The panel of a tab that is not open is not on the page.
              aria-controls={on ? `${id}-panel-${t.key}` : undefined}
              data-tab={t.key}
              onClick={() => onPick(t.key)}
              className={`relative shrink-0 border-b-2 px-2 py-1.5 text-sm whitespace-nowrap md:px-3 pointer-coarse:min-w-11 pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-top-1.25 pointer-coarse:after:-bottom-1.75 pointer-coarse:after:content-[''] ${on ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg'} ${focusRingFlush}`}
            >
              {t.label}
              {t.count === undefined ? null : <span className="text-muted tabular-nums"> {typeof t.count === 'string' ? t.count : whole.format(t.count)}</span>}
            </button>
          );
        })}
      </div>
      {children}
    </div>
  );
}
