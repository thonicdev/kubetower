/** How long one cluster may hold a turn before the next is asked. */
export const TURN_MS = 30_000;

/**
 * Runs asks at most `most` at a time, the rest in the order they came.
 *
 * An ask whose `signal` aborts leaves the line, or stops, and frees its turn.
 * One that never answers is stopped after `TURN_MS`: a few silent clusters
 * would otherwise keep every other one waiting.
 */
export function askInTurn(most: number): <T>(signal: AbortSignal, ask: (signal: AbortSignal) => Promise<T>) => Promise<T> {
  let running = 0;
  const line: (() => void)[] = [];

  function turn(signal: AbortSignal): Promise<void> {
    if (signal.aborted) return Promise.reject(gone(signal));
    if (running < most) {
      running += 1;
      return Promise.resolve();
    }
    return new Promise((resolve, reject) => {
      const enter = (): void => {
        signal.removeEventListener('abort', leave);
        resolve();
      };
      const leave = (): void => {
        line.splice(line.indexOf(enter), 1);
        reject(gone(signal));
      };
      line.push(enter);
      signal.addEventListener('abort', leave, { once: true });
    });
  }

  return async (signal, ask) => {
    await turn(signal);
    const own = new AbortController();
    let stop = (): void => undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const cut = new Promise<never>((_, reject) => {
      const end = (why: Error): void => {
        own.abort(why);
        reject(why);
      };
      stop = () => {
        end(gone(signal));
      };
      timer = setTimeout(() => {
        end(new Error(`No answer in ${String(TURN_MS / 1000)} seconds`));
      }, TURN_MS);
    });
    signal.addEventListener('abort', stop, { once: true });
    try {
      return await Promise.race([ask(own.signal), cut]);
    } finally {
      clearTimeout(timer);
      signal.removeEventListener('abort', stop);
      // The turn is handed to the next in line, or given back.
      const next = line.shift();
      if (next === undefined) running -= 1;
      else next();
    }
  };
}

function gone(signal: AbortSignal): Error {
  return signal.reason instanceof Error ? signal.reason : new DOMException('Aborted', 'AbortError');
}
