import { useLayoutEffect, useRef, useState, type RefObject } from 'react';

/**
 * Lists longer than this are drawn through the window below; a shorter one is
 * drawn whole, exactly as it always was.
 */
export const WINDOW_AFTER = 60;

/** Rows drawn above and below what is visible, so a fast scroll finds rows. */
const OVERSCAN = 12;

/** The viewport height assumed where none can be measured. */
const FALLBACK_VIEWPORT = 800;

/** A half-open range of row indexes, `[from, to)`. */
export interface Span {
  from: number;
  to: number;
}

/**
 * Rows that are not all one height: what names a row, and the height to count
 * for it until it has been drawn and read.
 */
export interface Uneven {
  key: (at: number) => string;
  guess: (at: number) => number;
}

/** The rows' tops, one more than there are rows: the last is the whole height. */
function topsOf(count: number, heights: ReadonlyMap<string, number>, uneven: Uneven): number[] {
  const tops = [0];
  for (let at = 0; at < count; at += 1) {
    tops.push((tops[at] as number) + (heights.get(uneven.key(at)) ?? uneven.guess(at)));
  }
  return tops;
}

/** The first row whose bottom is past `y`, or the row count. */
function rowAt(tops: readonly number[], y: number): number {
  let low = 0;
  let high = tops.length - 1;
  while (low < high) {
    const mid = (low + high) >> 1;
    if ((tops[mid + 1] as number) > y) high = mid;
    else low = mid + 1;
  }
  return low;
}

export function scrollParent(from: Element | null): HTMLElement | null {
  for (let at = from?.parentElement ?? null; at !== null; at = at.parentElement) {
    const overflow = getComputedStyle(at).overflowY;
    if (overflow === 'auto' || overflow === 'scroll' || overflow === 'overlay') return at;
  }
  return null;
}

/**
 * Which rows of a long table to draw: the ones in view plus an overscan, and
 * any row in `pinned` (the one holding the focus, the one whose menu is open),
 * so that scrolling never unmounts an element the person is working with.
 *
 * The table keeps being a native `<table>`: the rows not drawn are stood in for
 * by spacer rows of the same total height, so the scrollbar, the sticky head
 * and the column layout behave as with every row present. The position is read
 * from where the body sits against the nearest scrolling ancestor, so it does
 * not matter which element scrolls.
 *
 * Every row counts for `rowHeight`, unless the list says its rows are `uneven`:
 * then each one drawn is read, and counts for what it measured from there on,
 * drawn or not. A row counted for less than it is would shorten the list as it
 * leaves the page; at the end of the list that moves the scroll, which draws
 * the row again, without end.
 *
 * Returns the spans to draw, in order, and the height of any run of rows, for
 * the spacers that stand in the gaps between them (and before and after).
 */
export function useRowWindow(
  body: RefObject<HTMLTableSectionElement | null>,
  count: number,
  rowHeight: number,
  pinned: readonly number[],
  uneven?: Uneven,
): { spans: Span[]; heightOf: (from: number, to: number) => number } {
  const on = count > WINDOW_AFTER;
  const [seen, setSeen] = useState<Span>({ from: 0, to: Math.ceil(FALLBACK_VIEWPORT / rowHeight) });
  const [heights, setHeights] = useState<ReadonlyMap<string, number>>(new Map());
  // The same heights, for a measure that runs before the render they ask for.
  const known = useRef<{ width: number; heights: ReadonlyMap<string, number> }>({ width: 0, heights });
  const read = useRef<() => void>(() => undefined);
  const tops = on && uneven !== undefined ? topsOf(count, heights, uneven) : undefined;

  const spans = on ? spansOf(seen, count, pinned) : [{ from: 0, to: count }];

  /**
   * Reads the drawn rows, and returns every row's top. A row above the view
   * that is not as tall as it was counted has just moved those in view: the
   * scroll follows, so that they stay where they were.
   */
  const learn = (tbody: HTMLElement, scroller: Element | null, above: number, rows: Uneven): { tops: number[]; above: number } => {
    const { width } = tbody.getBoundingClientRect();
    // Another width wraps the lines otherwise: nothing read before holds.
    const same = width === known.current.width;
    const next = new Map(same ? known.current.heights : []);
    const before = topsOf(count, next, rows);
    let changed = !same;
    const drawn = tbody.querySelectorAll('tr[data-rowid]');
    let one = 0;
    for (const span of spans) {
      for (let at = span.from; at < span.to; at += 1) {
        const height = drawn[one++]?.getBoundingClientRect().height ?? 0;
        const key = rows.key(at);
        if (height <= 0 || Math.abs((next.get(key) ?? 0) - height) < 0.5) continue;
        next.set(key, height);
        changed = true;
      }
    }
    if (!changed) return { tops: before, above };
    known.current = { width, heights: next };
    setHeights(next);
    const now = topsOf(count, next, rows);
    const first = rowAt(before, above);
    const moved = same ? (now[first] as number) - (before[first] as number) : 0;
    if (Math.abs(moved) < 0.5) return { tops: now, above };
    (scroller ?? document.documentElement).scrollTop += moved;
    return { tops: now, above: above + moved };
  };

  const measure = (): void => {
    const tbody = body.current;
    if (tbody === null) return;
    const scroller = scrollParent(tbody);
    const top = scroller === null ? 0 : scroller.getBoundingClientRect().top;
    const height = (scroller === null ? window.innerHeight : scroller.clientHeight) || FALLBACK_VIEWPORT;
    const above = top - tbody.getBoundingClientRect().top;
    let from = Math.max(0, Math.floor(above / rowHeight));
    let to = Math.max(from, Math.ceil((above + height) / rowHeight));
    if (uneven !== undefined) {
      const now = learn(tbody, scroller, above, uneven);
      from = rowAt(now.tops, now.above);
      to = Math.min(count, rowAt(now.tops, now.above + height) + 1);
    }
    setSeen((was) => (was.from === from && was.to === to ? was : { from, to }));
  };

  // After every render: a new answer or a filter moves the body under the
  // viewport without a scroll event. The scroll listener below reads through
  // the ref, so it always calls the measure of the latest render.
  useLayoutEffect(() => {
    read.current = measure;
    // A microtask, so the state is set from a callback and not in the effect's
    // body; it still runs before the browser paints.
    if (on) queueMicrotask(measure);
  });

  useLayoutEffect(() => {
    if (!on) return;
    const tbody = body.current;
    if (tbody === null) return;
    const scroller = scrollParent(tbody);
    const target: HTMLElement | Window = scroller ?? window;
    let frame = 0;
    const later = (): void => {
      if (frame !== 0) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        read.current();
      });
    };
    target.addEventListener('scroll', later, { passive: true });
    window.addEventListener('resize', later);
    const watch = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(later);
    if (scroller !== null) watch?.observe(scroller);
    return () => {
      target.removeEventListener('scroll', later);
      window.removeEventListener('resize', later);
      watch?.disconnect();
      if (frame !== 0) cancelAnimationFrame(frame);
    };
  }, [on, body]);

  const heightOf = (from: number, to: number): number =>
    tops === undefined ? (to - from) * rowHeight : (tops[to] as number) - (tops[from] as number);
  return { spans, heightOf };
}

/** The rows in view with their overscan, and the pinned ones, in order. */
function spansOf(seen: Span, count: number, pinned: readonly number[]): Span[] {
  const from = Math.max(0, Math.min(seen.from, count) - OVERSCAN);
  const to = Math.min(count, Math.max(seen.to, from) + OVERSCAN);
  const spans: Span[] = [{ from, to }];
  for (const at of pinned) {
    if (at < 0 || at >= count) continue;
    spans.push({ from: at, to: at + 1 });
  }
  spans.sort((a, b) => a.from - b.from);
  const merged: Span[] = [];
  for (const span of spans) {
    const last = merged[merged.length - 1];
    if (last !== undefined && span.from <= last.to) last.to = Math.max(last.to, span.to);
    else merged.push({ ...span });
  }
  return merged;
}
