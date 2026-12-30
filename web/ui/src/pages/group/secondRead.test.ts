import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { STATE_LIMIT_MS, secondRead } from './secondRead';

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

describe('the second read of an extra', () => {
  const page = () => new AbortController();
  const never = (): Promise<string> => new Promise(() => undefined);

  it('gives its answer, and nothing where it fails', async () => {
    expect(await secondRead(() => Promise.resolve('read'), Date.now(), page().signal)).toBe('read');
    expect(await secondRead(() => Promise.reject(new Error('refused')), Date.now(), page().signal)).toBeUndefined();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('ends before the time of both is up, however long the first took, and drops its request', async () => {
    const since = Date.now();
    vi.advanceTimersByTime(20_000);
    let own: AbortSignal | undefined;
    const reading = secondRead(
      (signal) => {
        own = signal;
        return never();
      },
      since,
      page().signal,
    );
    await vi.advanceTimersByTimeAsync(5_000);
    expect(own?.aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(4_000);
    expect(own?.aborted).toBe(true);
    expect(await reading).toBeUndefined();
    expect(Date.now() - since).toBeLessThan(STATE_LIMIT_MS);
  });

  it('is not asked where the first took all of the time', async () => {
    const read = vi.fn(never);
    expect(await secondRead(read, Date.now() - STATE_LIMIT_MS, page().signal)).toBeUndefined();
    expect(read).not.toHaveBeenCalled();
  });

  it('is given up with the page', async () => {
    const left = page();
    const reading = secondRead(never, Date.now(), left.signal);
    left.abort();
    await expect(reading).rejects.toThrow();
    await expect(secondRead(never, Date.now(), left.signal)).rejects.toThrow();
  });
});
