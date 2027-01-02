import { useLayoutEffect, useRef, type ReactNode, type RefObject } from 'react';

import { useMedia } from './useWindowFacts';

const ROW = '[data-row-key]';
const CONTROL = 'a[href], button, input, select, textarea, summary, [tabindex]';
const nameOf = (e: Element): string => e.getAttribute('aria-label') ?? e.textContent;

/** The row of `list` that took the place of the one `old` was in, by the key the page gave to both. */
function rowFor(list: HTMLElement | null, old: Element | null): HTMLElement | undefined {
  const key = old?.closest(ROW)?.getAttribute('data-row-key');
  return key == null ? undefined : [...(list?.querySelectorAll<HTMLElement>(ROW) ?? [])].find((e) => e.getAttribute('data-row-key') === key);
}

/** The same control of that row, else its first: the keyboard stays on the row. */
function controlFor(list: HTMLElement | null, old: Element): HTMLElement | undefined {
  const controls = [...(rowFor(list, old)?.querySelectorAll<HTMLElement>(CONTROL) ?? [])];
  return controls.find((e) => e.tagName === old.tagName && nameOf(e) === nameOf(old)) ?? controls[0];
}

/** What a row is compared within: the page, or the dialog it is in. */
const layerOf = (e: Element): Element | null => e.closest('dialog, [role="dialog"], [role="alertdialog"]');

/** Whether the page stands at its top. */
function atTop(e: HTMLElement): boolean {
  for (let box = e.parentElement; box !== null; box = box.parentElement) if (box.scrollTop > 0) return false;
  return true;
}

/** The row the last turn kept in sight, and where it left it: the page's, whichever list it is in. */
let brought: { row: Element; top: number } | null = null;

/** That row, until the page is scrolled: the turn's own scroll is not the person's. */
function rowBrought(): Element | null {
  if (brought === null) return null;
  const { top, bottom } = brought.row.getBoundingClientRect();
  if (!brought.row.isConnected || Math.abs(top - brought.top) > 1 || bottom <= 0 || top >= window.innerHeight) brought = null;
  return brought?.row ?? null;
}

/** Has a row in sight after a turn: in sight, it does not move; in part, no more than it takes. */
function bring(row: Element): void {
  const { top, bottom } = row.getBoundingClientRect();
  row.scrollIntoView({ block: bottom > 0 && top < window.innerHeight ? 'nearest' : 'center' });
  brought = { row, top: row.getBoundingClientRect().top };
}

/**
 * The row being read: the focused one where it is in sight, else the one that
 * a turn has just kept, else the first of the page's rows that reaches the
 * middle of the window. By place and not by what is drawn there: a menu or a
 * dialog may be over it. At the top of the page nobody has read past its head
 * yet, and a turn leaves it there.
 */
function rowRead(list: HTMLElement): Element | null {
  const held = document.activeElement?.closest(ROW);
  const box = held?.getBoundingClientRect();
  if (held != null && box !== undefined && list.contains(held) && box.bottom > 0 && box.top < window.innerHeight) return held;
  const kept = rowBrought();
  if (kept !== null) return list.contains(kept) ? kept : null;
  if (atTop(list)) return null;
  const layer = layerOf(list);
  for (const row of document.querySelectorAll(ROW)) {
    const { top, bottom, height } = row.getBoundingClientRect();
    if (height === 0 || bottom < window.innerHeight / 2 || layerOf(row) !== layer) continue;
    // Another list's: that one keeps it.
    return top < window.innerHeight && list.contains(row) ? row : null;
  }
  return null;
}

/** How long after a change the row being read is noted: once for all that changed in between. */
const NOTE_MS = 100;

/**
 * Whether the window is a phone's, where a table of several columns has no
 * room: `sm` starts at 640. A phone that is turned swaps the one for the other:
 * the row being read and the focus are found again in what took its place.
 * `list` is around both, and each row in it has a `data-row-key` of its own,
 * the same in the table and in the list.
 */
export function usePhone(list: RefObject<HTMLElement | null>): boolean {
  const phone = useMedia('(max-width: 639.98px)');
  // The elements themselves: taken out of the page, they still say which they were.
  const held = useRef<Element | null>(null);
  const read = useRef<Element | null>(null);
  useLayoutEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    // Noted before the phone is turned: once it is, the former rows have another height. Never put off by what
    // follows: a terminal under the page writes all the time, and so may the page over its rows.
    const later = (): void => {
      if (timer !== undefined) return;
      timer = setTimeout(() => {
        timer = undefined;
        read.current = list.current === null ? null : rowRead(list.current);
      }, NOTE_MS);
    };
    const entered = (e: FocusEvent): void => {
      held.current = e.target instanceof Element && list.current?.contains(e.target) === true ? e.target : null;
      later();
    };
    // Left by the person, and not because it was taken out of the page: let go.
    const left = (e: FocusEvent): void => {
      const from = e.target;
      queueMicrotask(() => {
        if (from === held.current && from instanceof Element && from.isConnected && from !== document.activeElement) held.current = null;
      });
    };
    // A filter or another page changes the rows, and may scroll nothing.
    const rows = new MutationObserver(later);
    rows.observe(document.body, { childList: true, subtree: true });
    // A filter may draw the whole list anew, and the phone be turned with nothing scrolled since.
    later();
    window.addEventListener('scroll', later, { capture: true, passive: true });
    window.addEventListener('focusin', entered);
    window.addEventListener('focusout', left);
    return () => {
      clearTimeout(timer);
      rows.disconnect();
      window.removeEventListener('scroll', later, true);
      window.removeEventListener('focusin', entered);
      window.removeEventListener('focusout', left);
    };
  }, [list]);
  useLayoutEffect(() => {
    const was = held.current;
    if (was !== null && !was.isConnected) {
      held.current = null;
      controlFor(list.current, was)?.focus({ preventScroll: true });
    }
    const row = read.current?.isConnected === false ? rowFor(list.current, read.current) : undefined;
    if (row === undefined) return;
    read.current = row;
    bring(row);
    // Each list of a page is drawn again on its own: one above this one may come after it, and move the row.
    requestAnimationFrame(() => {
      if (brought?.row === row && row.isConnected) bring(row);
    });
  }, [phone, list]);
  return phone;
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
    <ul aria-label={label} data-phone-list="" className={`flex flex-col divide-y ${bare ? 'divide-line/60' : 'divide-line rounded-lg border border-line bg-panel'}`}>
      {children}
    </ul>
  );
}

export interface PhoneRowProps {
  /** Its own in the list, and the same as its table row's `data-row-key`. */
  rowKey: string;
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

/** The name's link takes a finger over 44px, past its text and unseen, on every line of it. */
const NAME_TOUCH =
  "pointer-coarse:[&_a]:relative pointer-coarse:[&_a]:inline-block pointer-coarse:[&_a]:max-w-full pointer-coarse:[&_a]:after:absolute pointer-coarse:[&_a]:after:top-1/2 pointer-coarse:[&_a]:after:left-1/2 pointer-coarse:[&_a]:after:h-full pointer-coarse:[&_a]:after:min-h-11 pointer-coarse:[&_a]:after:w-[calc(100%+1rem)] pointer-coarse:[&_a]:after:min-w-11 pointer-coarse:[&_a]:after:-translate-1/2 pointer-coarse:[&_a]:after:content-['']"; // style-allow: the name's own width and 8px on each side, which no step says

/** A control under the name is over that area, and keeps its own press. */
const UNDER_TOUCH = 'pointer-coarse:[&_:where(a,button,input,select,textarea):not(.absolute,.sr-only)]:relative';

/** A figure is on one line, whatever its length. */
const FIGURE = '[&_.tabular-nums]:whitespace-nowrap';

export function PhoneRow({ rowKey, name, end, children, bare = false, ...data }: PhoneRowProps): ReactNode {
  return (
    <li {...data} data-row-key={rowKey} className={`flex min-w-0 flex-col gap-1 py-2 text-xs wrap-anywhere ${FIGURE} ${UNDER_TOUCH} ${bare ? '' : 'px-3'}`}>
      {/* The name keeps 5rem at least: with less, what ends the row goes under it. */}
      <div className="flex flex-wrap items-start gap-x-3 gap-y-1">
        <span className={`min-w-0 flex-1 basis-20 text-sm ${NAME_TOUCH}`} data-name="">
          {name}
        </span>
        {end === undefined || end === null ? null : <span className="ml-auto flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2 pt-0.5">{end}</span>}
      </div>
      {children}
    </li>
  );
}
