import { useSyncExternalStore } from 'react';

/** One store per query, kept while the window's `matchMedia` is the same
 *  one: a render reads it and subscribes with the same function, so React
 *  keeps the subscription. A test that stubs another `matchMedia` gets a new
 *  store. */
interface MediaStore {
  source: unknown;
  subscribe: (changed: () => void) => () => void;
  matches: () => boolean;
}

const stores = new Map<string, MediaStore>();

function mediaStore(query: string): MediaStore {
  const source: unknown = window.matchMedia;
  const known = stores.get(query);
  if (known !== undefined && known.source === source) return known;
  let list: MediaQueryList | null | undefined;
  const read = (): MediaQueryList | null => {
    if (list === undefined) list = typeof window.matchMedia === 'function' ? window.matchMedia(query) : null;
    return list;
  };
  const store: MediaStore = {
    source,
    subscribe: (changed) => {
      const now = read();
      if (now === null) return () => undefined;
      now.addEventListener('change', changed);
      return () => {
        now.removeEventListener('change', changed);
      };
    },
    matches: () => read()?.matches ?? false,
  };
  stores.set(query, store);
  return store;
}

/** Whether `query` matches now, following every change; false where the
 *  window has no `matchMedia` (a test's jsdom). */
export function useMedia(query: string): boolean {
  const store = mediaStore(query);
  return useSyncExternalStore(store.subscribe, store.matches, () => false);
}

function subscribeResize(changed: () => void): () => void {
  window.addEventListener('resize', changed);
  return () => {
    window.removeEventListener('resize', changed);
  };
}

const height = (): number => window.innerHeight;

/** The window's inner height, following a resize and a rotation. */
export function useWindowHeight(): number {
  return useSyncExternalStore(subscribeResize, height, () => 0);
}
