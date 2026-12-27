import { useLayoutEffect, useRef, type RefObject } from 'react';

/**
 * What a control last asked for, where the answer is drawn a moment later: a
 * filter kept in the address, say, that a press turns on and the next one
 * turns off.
 *
 * A press reads this and not what is drawn, then writes what it asks for. Two
 * quick presses both count: read from the drawing, the second would repeat the
 * first. Whatever is drawn next is the truth again, so a Back, or an ask that
 * something else replaced, leaves nothing behind.
 */
export function useAsked<T>(drawn: T): RefObject<T> {
  const asked = useRef(drawn);
  useLayoutEffect(() => {
    asked.current = drawn;
  });
  return asked;
}
