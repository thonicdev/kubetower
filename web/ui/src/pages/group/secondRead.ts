/** How long an extra has to give its state. Past it the read is dropped and the next one starts. */
export const STATE_LIMIT_MS = 30_000;

/** What is kept of that time to answer with the first read alone. */
const SPARE_MS = 2_000;

/**
 * What an extra's `home` reads after the read its state is made from, or
 * nothing where that fails or is late: what was found first is then said all
 * the same. `since` is when `home` was called, whose time the two reads share.
 */
export async function secondRead<T>(read: (signal: AbortSignal) => Promise<T>, since: number, signal: AbortSignal): Promise<T | undefined> {
  signal.throwIfAborted();
  const left = since + STATE_LIMIT_MS - SPARE_MS - Date.now();
  if (left <= 0) return undefined;
  const reading = new AbortController();
  let end: () => void = () => undefined;
  const ended = new Promise<undefined>((done) => {
    end = () => {
      done(undefined);
      reading.abort();
    };
  });
  const timer = setTimeout(end, left);
  signal.addEventListener('abort', end);
  try {
    const answer = await Promise.race([read(reading.signal).catch(() => undefined), ended]);
    signal.throwIfAborted();
    return answer;
  } finally {
    clearTimeout(timer);
    signal.removeEventListener('abort', end);
  }
}
