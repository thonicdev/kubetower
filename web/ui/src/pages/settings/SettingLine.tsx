import type { ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';

/** The card of one subject of Settings, and its heading. */
export const CARD = 'min-w-0 rounded-lg border border-line bg-panel px-3 pt-2.5 pb-1.5';
export const CARD_TITLE = 'flex min-w-0 flex-wrap items-center gap-2 text-base font-medium';

/** A box a value is typed or picked in, 32 px tall. Always in a `FieldRoom`. */
export const FIELD = 'relative h-8 min-w-0 rounded-md border border-line bg-panel-2 px-2';

/**
 * The room of a field, and its name. Under a finger the field stays 32 px tall
 * and its label takes the press 6 px above and below it: 44 px, in room of its
 * own, so no neighbour's press is taken.
 */
export function FieldRoom({
  label,
  field,
  className = '',
  children,
}: {
  label: string;
  /** The field's `id`. */
  field: string;
  className?: string;
  children: ReactNode;
}): ReactNode {
  return (
    <span className={`relative flex min-w-0 pointer-coarse:my-1.5 ${className}`}>
      <label htmlFor={field} className="absolute inset-0 pointer-coarse:-inset-y-1.5">
        <span className="sr-only">{label}</span>
      </label>
      {children}
    </span>
  );
}

/**
 * One setting on one line: its name, then what it holds at the right. Where
 * the two do not fit, a badge goes under the name; a switch keeps its place.
 *
 * `tip` is the detail behind the name, a press away; `below` is what the last
 * write of this setting has to say.
 */
export function SettingLine({
  name,
  tip,
  badge,
  below,
  wide = false,
  children,
  ...data
}: {
  name: string;
  tip?: string | undefined;
  badge?: ReactNode;
  below?: ReactNode;
  /** What it holds takes the whole width on a phone: a field to type in. */
  wide?: boolean;
  children: ReactNode;
  [data: `data-${string}`]: string | undefined;
}): ReactNode {
  return (
    <div className="border-t border-line/50 py-1.5 text-sm first-of-type:border-t-0" {...data}>
      <div className={`flex min-h-7 items-center justify-between gap-x-3 gap-y-1 pointer-coarse:min-h-11 ${wide ? 'max-sm:flex-wrap' : ''}`}>
        {/* A badge wider than its room wraps: it is never cut. */}
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 [&_[data-pill]]:whitespace-normal">
          {tip === undefined ? <span className="min-w-0 wrap-break-word">{name}</span> : <DetailTip text={tip}>{name}</DetailTip>}
          {badge}
        </span>
        <span className={`flex items-center gap-2 ${wide ? 'min-w-0 max-sm:w-full' : 'shrink-0'}`}>{children}</span>
      </div>
      {below}
    </div>
  );
}
