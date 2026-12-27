import { useEffect, useRef, useState, type FocusEvent, type ReactNode } from 'react';

import { Icon } from '../components/Icon';

const FADE = 'pointer-events-none absolute inset-y-0 flex w-10 items-center from-bg to-transparent text-muted sm:hidden';

/** The width of the fade: what a filter reached from the keyboard is brought clear of. */
const CLEAR = 40;

/** A browser leaves alone a filter that shows more than a few pixels, so one can hold the focus half under the fade. A press moves nothing. */
function clear({ currentTarget: line, target }: FocusEvent<HTMLUListElement>): void {
  if (line.scrollWidth <= line.clientWidth || !target.matches(':focus-visible')) return;
  const [box, chip] = [line.getBoundingClientRect(), target.getBoundingClientRect()];
  if (chip.left < box.left + CLEAR) line.scrollLeft -= box.left + CLEAR - chip.left;
  else if (chip.right > box.right - CLEAR) line.scrollLeft += chip.right - box.right + CLEAR;
}

/**
 * The filters: on a phone one line that scrolls, and as many lines as they need
 * above it. Each side that holds more is faded and has an arrow, for a line that
 * ends between two filters. The one picked is brought into view, and one reached
 * from the keyboard clears the fade.
 */
export function ChipLine({ label, picked, gap = 'gap-2', children }: { label: string; picked: string; gap?: string; children: ReactNode }): ReactNode {
  const line = useRef<HTMLUListElement>(null);
  const [more, setMore] = useState({ before: false, after: false });
  useEffect(() => {
    const node = line.current;
    if (node === null) return;
    const read = () => {
      const next = { before: node.scrollLeft > 1, after: node.scrollWidth - node.clientWidth - node.scrollLeft > 1 };
      setMore((was) => (was.before === next.before && was.after === next.after ? was : next));
    };
    read();
    node.addEventListener('scroll', read, { passive: true });
    // Absent in jsdom, where nothing has a width.
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(read);
    observer?.observe(node);
    return () => {
      node.removeEventListener('scroll', read);
      observer?.disconnect();
    };
  }, [children]);
  useEffect(() => {
    const node = line.current;
    const on = node?.querySelector<HTMLElement>('[aria-pressed="true"]');
    if (node === null || on === null || on === undefined || node.scrollWidth <= node.clientWidth) return;
    const [box, chip] = [node.getBoundingClientRect(), on.getBoundingClientRect()];
    if (chip.left < box.left || chip.right > box.right) node.scrollLeft += chip.left - box.left - (box.width - chip.width) / 2;
  }, [picked]);
  return (
    <div className="relative min-w-0 max-sm:-mx-1">
      <ul ref={line} onFocus={clear} data-filters="" aria-label={label} className={`flex ${gap} max-sm:-my-1 max-sm:scroll-px-10 max-sm:overflow-x-auto max-sm:px-1 max-sm:py-1 max-sm:[scrollbar-width:none] sm:flex-wrap`}>
        {children}
      </ul>
      {more.before ? <span aria-hidden="true" data-more="before" className={`${FADE} left-0 bg-linear-to-r`}><Icon name="chevron" className="size-3 rotate-180" /></span> : null}
      {more.after ? <span aria-hidden="true" data-more="after" className={`${FADE} right-0 justify-end bg-linear-to-l`}><Icon name="chevron" className="size-3" /></span> : null}
    </div>
  );
}
