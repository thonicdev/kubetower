import type { ReactNode } from 'react';

import { useMedia } from './useWindowFacts';

/** Whether the window is a phone's, where a table of several columns has no room: `sm` starts at 640. */
export function usePhone(): boolean {
  return useMedia('(max-width: 639.98px)');
}

/**
 * What a table becomes on a phone: one entry per row of it, on the full width,
 * so nothing is read by scrolling sideways. One look for every page: a table
 * is drawn, or this, never both (`usePhone`).
 *
 * `bare` is for a list inside a card, which has the frame already.
 */
export function PhoneList({ label, bare = false, children }: { label: string; bare?: boolean; children: ReactNode }): ReactNode {
  return (
    <ul aria-label={label} data-phone-list="" className={`flex flex-col divide-y ${bare ? 'divide-line/60' : 'divide-line overflow-hidden rounded-lg border border-line bg-panel'}`}>
      {children}
    </ul>
  );
}

export interface PhoneRowProps {
  /** What the row is: whole, on as many lines as it takes. */
  name: ReactNode;
  /** Its state or its count, at the right of the name. */
  end?: ReactNode;
  /** The other values, each child a line. */
  children?: ReactNode;
  /** In a card, whose own padding is the row's. */
  bare?: boolean;
  [data: `data-${string}`]: string | undefined;
}

export function PhoneRow({ name, end, children, bare = false, ...data }: PhoneRowProps): ReactNode {
  return (
    <li {...data} className={`flex min-w-0 flex-col gap-1 py-2 text-xs ${bare ? '' : 'px-3'}`}>
      <div className="flex items-start justify-between gap-3">
        <span className="min-w-0 text-sm wrap-anywhere" data-name="">
          {name}
        </span>
        {end === undefined || end === null ? null : <span className="flex shrink-0 items-center gap-2 pt-0.5">{end}</span>}
      </div>
      {children}
    </li>
  );
}
