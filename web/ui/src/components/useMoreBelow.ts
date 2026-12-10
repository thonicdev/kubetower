import { useEffect, useState } from 'react';

/**
 * Whether the element `find` returns has content below what it shows: true
 * while it is not scrolled to its end. Read on mount, on scroll, and when the
 * element or its first child changes size (a filter that removes rows).
 *
 * `find` runs once, after mount: the element must exist by then.
 */
export function useMoreBelow(find: () => Element | null | undefined): boolean {
  const [more, setMore] = useState(false);
  useEffect(() => {
    const box = find();
    if (!(box instanceof HTMLElement)) return undefined;
    const read = (): void => {
      setMore(box.scrollTop + box.clientHeight < box.scrollHeight - 1);
    };
    const frame = requestAnimationFrame(read);
    box.addEventListener('scroll', read, { passive: true });
    const sized = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(read);
    sized?.observe(box);
    if (box.firstElementChild !== null) sized?.observe(box.firstElementChild);
    return () => {
      cancelAnimationFrame(frame);
      box.removeEventListener('scroll', read);
      sized?.disconnect();
    };
    // `find` is read once, on mount, by contract.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return more;
}
