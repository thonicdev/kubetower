import { useSyncExternalStore } from 'react';

/** Whether `query` matches now, following every change; false where the
 *  window has no `matchMedia` (a test's jsdom). */
export function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (changed) => {
      if (typeof window.matchMedia !== 'function') return () => undefined;
      const list = window.matchMedia(query);
      list.addEventListener('change', changed);
      return () => {
        list.removeEventListener('change', changed);
      };
    },
    () => typeof window.matchMedia === 'function' && window.matchMedia(query).matches,
    () => false,
  );
}

/** The window's inner height, following a resize and a rotation. */
export function useWindowHeight(): number {
  return useSyncExternalStore(
    (changed) => {
      window.addEventListener('resize', changed);
      return () => {
        window.removeEventListener('resize', changed);
      };
    },
    () => window.innerHeight,
    () => 0,
  );
}
