import type { ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';

/** The card of one subject of Settings, and its heading. */
export const CARD = 'min-w-0 rounded-lg border border-line bg-panel px-3 pt-2.5 pb-1.5';
export const CARD_TITLE = 'flex min-w-0 flex-wrap items-center gap-2 text-base font-medium';

/** A box a value is typed or picked in: as tall as a finger needs under one. */
export const FIELD = 'h-8 min-w-0 rounded-md border border-line bg-panel-2 px-2 pointer-coarse:h-11';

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
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          {tip === undefined ? <span>{name}</span> : <DetailTip text={tip}>{name}</DetailTip>}
          {badge}
        </span>
        <span className={`flex items-center gap-2 ${wide ? 'min-w-0 max-sm:w-full' : 'shrink-0'}`}>{children}</span>
      </div>
      {below}
    </div>
  );
}
