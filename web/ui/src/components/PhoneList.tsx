import { useLayoutEffect, useRef, type ReactNode } from 'react';

import { useMedia } from './useWindowFacts';

/** A row by the attribute the table's and the list's both carry. */
interface RowKey {
  attribute: string;
  value: string;
}

interface Held {
  row: RowKey;
  name: string;
}

const CONTROL = 'a[href], button';
const nameOf = (e: Element): string => e.getAttribute('aria-label') ?? e.textContent;

function keyOf(row: Element | null | undefined): RowKey | null {
  const attribute = row?.getAttributeNames().find((n) => n.startsWith('data-'));
  return attribute === undefined ? null : { attribute, value: row?.getAttribute(attribute) ?? '' };
}

const rowsNow = (): Element[] => [...document.querySelectorAll('table tr, [data-phone-list] > li')].filter((e) => keyOf(e) !== null);
const find = (key: RowKey | null): Element | undefined => (key === null ? undefined : rowsNow().find((e) => e.getAttribute(key.attribute) === key.value));
const heldRow = (): Element | undefined => rowsNow().find((e) => e.contains(document.activeElement));

/** The control that has the focus, by its row and its name. */
function heldNow(): Held | null {
  const row = keyOf(heldRow());
  return row === null || document.activeElement === null ? null : { row, name: nameOf(document.activeElement) };
}

/** The row being read: the focused one where it is in sight, else the one at the middle of the window once the first is above it. */
function readNow(): RowKey | null {
  const box = heldRow()?.getBoundingClientRect();
  if (box !== undefined && box.bottom > 0 && box.top < window.innerHeight) return keyOf(heldRow());
  const rows = rowsNow();
  if ((rows[0]?.getBoundingClientRect().top ?? 0) >= 0) return null;
  return keyOf(rows.find((e) => e.getBoundingClientRect().bottom >= window.innerHeight / 2));
}

/** How long the page has to stand still before the row being read is noted. */
const STILL_MS = 100;

/**
 * Whether the window is a phone's, where a table of several columns has no
 * room: `sm` starts at 640. A phone that is turned swaps the one for the other:
 * the row being read and the focus are found again in what took its place.
 */
export function usePhone(): boolean {
  const phone = useMedia('(max-width: 639.98px)');
  const held = useRef<Held | null>(null);
  const place = useRef<RowKey | null>(null);
  useLayoutEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    // Noted before the phone is turned: once it is, the former rows have another height.
    const later = (): void => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        place.current = readNow();
      }, STILL_MS);
    };
    // A resize is said before the media query's change, and here before any other listener: the former rows are still there.
    const turned = (): void => {
      held.current = heldNow();
      later();
    };
    window.addEventListener('scroll', later, { capture: true, passive: true });
    window.addEventListener('focusin', later);
    window.addEventListener('resize', turned, true);
    return () => {
      clearTimeout(timer);
      window.removeEventListener('scroll', later, true);
      window.removeEventListener('focusin', later);
      window.removeEventListener('resize', turned, true);
    };
  }, []);
  useLayoutEffect(() => {
    const was = held.current;
    held.current = null;
    if (was !== null) {
      const controls = [...(find(was.row)?.querySelectorAll<HTMLElement>(CONTROL) ?? [])];
      (controls.find((e) => nameOf(e) === was.name) ?? controls[0])?.focus({ preventScroll: true });
    }
    // jsdom has no scrollIntoView.
    (find(place.current) as Partial<Element> | undefined)?.scrollIntoView?.({ block: 'center' });
  }, [phone]);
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

/** The name's link takes a finger over 44px, past its text and unseen. */
const NAME_TOUCH =
  "pointer-coarse:[&_a]:relative pointer-coarse:[&_a]:after:absolute pointer-coarse:[&_a]:after:-inset-x-2 pointer-coarse:[&_a]:after:-inset-y-3.5 pointer-coarse:[&_a]:after:content-['']";

export function PhoneRow({ name, end, children, bare = false, ...data }: PhoneRowProps): ReactNode {
  return (
    <li {...data} className={`flex min-w-0 flex-col gap-1 py-2 text-xs wrap-anywhere ${bare ? '' : 'px-3'}`}>
      <div className="flex items-start justify-between gap-3">
        <span className={`min-w-0 text-sm ${NAME_TOUCH}`} data-name="">
          {name}
        </span>
        {end === undefined || end === null ? null : <span className="flex shrink-0 items-center gap-2 pt-0.5">{end}</span>}
      </div>
      {children}
    </li>
  );
}
