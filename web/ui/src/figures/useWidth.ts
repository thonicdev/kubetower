import { useLayoutEffect, useRef, useState, type RefObject } from 'react';

/** The width of a box in pixels, 0 before it is laid out: a drawing whose text
 *  must keep its size is laid out to its room rather than scaled into it. */
export function useWidth<T extends HTMLElement>(): [RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const box = ref.current;
    if (box === null) return;
    const read = () => setWidth(Math.floor(box.getBoundingClientRect().width));
    read();
    const watch = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(read);
    watch?.observe(box);
    return () => watch?.disconnect();
  }, []);
  return [ref, width];
}
