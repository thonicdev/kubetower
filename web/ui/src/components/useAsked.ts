import { useCallback, useLayoutEffect, useRef } from 'react';

/**
 * What a control last asked for, where the answer is drawn a moment later: a
 * filter kept in the address, say, that a press turns on and the next one
 * turns off.
 *
 * A press gives how it changes what was asked, and is answered with what to
 * ask for now. Two quick presses both count: worked out from the drawing, the
 * second would repeat the first. Whatever is drawn next is the truth again, so
 * a Back, or an ask that something else replaced, leaves nothing behind.
 */
export function useAsked<T>(drawn: T): (change: (was: T) => T) => T {
  const asked = useRef(drawn);
  useLayoutEffect(() => {
    asked.current = drawn;
  });
  return useCallback((change) => {
    asked.current = change(asked.current);
    return asked.current;
  }, []);
}
