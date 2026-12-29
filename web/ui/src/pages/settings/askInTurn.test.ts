import { afterEach, describe, expect, it, vi } from 'vitest';

import { askInTurn, TURN_MS } from './askInTurn';

afterEach(() => {
  vi.useRealTimers();
});

const live = (): AbortSignal => new AbortController().signal;
const tick = async (): Promise<void> => {
  for (let i = 0; i < 10; i += 1) await Promise.resolve();
};

describe('asking in turn', () => {
  it('asks no more than its number at once, the rest in order', async () => {
    const run = askInTurn(2);
    const started: number[] = [];
    const finish: ((value: number) => void)[] = [];
    const all = [0, 1, 2, 3].map((n) =>
      run(live(), () => {
        started.push(n);
        return new Promise<number>((resolve) => (finish[n] = resolve));
      }),
    );
    await tick();
    expect(started).toEqual([0, 1]);
    finish[1]?.(1);
    await tick();
    expect(started).toEqual([0, 1, 2]);
    finish[0]?.(0);
    await tick();
    expect(started).toEqual([0, 1, 2, 3]);
    finish[2]?.(2);
    finish[3]?.(3);
    expect(await Promise.all(all)).toEqual([0, 1, 2, 3]);
  });

  it('gives the turn of a refused ask to the next', async () => {
    const run = askInTurn(1);
    const refused = run(live(), () => Promise.reject(new Error('refused')));
    const next = run(live(), () => Promise.resolve('answered'));
    await expect(refused).rejects.toThrow('refused');
    expect(await next).toBe('answered');
  });

  it('never starts an ask that left the line, and stops one under way', async () => {
    const run = askInTurn(1);
    const first = new AbortController();
    const second = new AbortController();
    let inner: AbortSignal | undefined;
    const under = run(first.signal, (signal) => {
      inner = signal;
      return new Promise((_, reject) => {
        signal.addEventListener('abort', () => {
          reject(new Error('stopped'));
        });
      });
    });
    const asked = vi.fn(() => Promise.resolve());
    const waiting = run(second.signal, asked);
    await tick();
    second.abort();
    await expect(waiting).rejects.toThrow();
    first.abort();
    await expect(under).rejects.toThrow('stopped');
    expect(inner?.aborted).toBe(true);
    expect(asked).not.toHaveBeenCalled();
    // And the turn is free again.
    expect(await run(live(), () => Promise.resolve('free'))).toBe('free');
  });

  it('stops one that never answers, and asks the next', async () => {
    vi.useFakeTimers();
    const run = askInTurn(1);
    const silent = run(live(), () => new Promise(() => undefined));
    const said = expect(silent).rejects.toThrow('No answer in 30 seconds');
    const next = run(live(), () => Promise.resolve('answered'));
    await vi.advanceTimersByTimeAsync(TURN_MS);
    await said;
    expect(await next).toBe('answered');
  });
});
