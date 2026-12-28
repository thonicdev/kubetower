import { useQueries, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useState } from 'react';

import type { Extension, ExtensionState } from '../../extension';
import type { Level } from '../../figures/level';
import { useShell } from '../../shell/ShellContext';

/** How long an extra's state is served before it is read again. */
export const STATE_STALE_MS = 5 * 60_000;

/** How long an extra has to give its state. Past it the read is dropped and the next one starts. */
export const STATE_LIMIT_MS = 30_000;

/** What an extra answered. Neither a state nor an error: it is being read, or waits for its turn. */
export interface ExtraAnswer {
  state?: ExtensionState;
  error?: unknown;
}

type Asked = Extension & { home: NonNullable<Extension['home']> };

/**
 * The state of each of these extras that has one to give, by its key. Read one
 * after another, never together, and not again before five minutes: opening the
 * page costs a cluster no more than one extra's page at a time. Those that read
 * the whole cluster come last, and none holds the next more than half a minute.
 * An answer already too old as the page opens is not given: it is being read again.
 */
export function useExtraStates(cluster: string, keys: readonly string[]): ReadonlyMap<string, ExtraAnswer> {
  const { extensions } = useShell();
  const client = useQueryClient();
  const [opened] = useState(() => Date.now());
  const wanted = keys.join(',');
  const asked = useMemo(
    () =>
      wanted
        .split(',')
        .flatMap((key) => extensions.filter((one): one is Asked => one.key === key && one.home !== undefined))
        .sort((a, b) => Number(a.homeIsHeavy === true) - Number(b.homeIsHeavy === true)),
    [wanted, extensions],
  );
  // Watched here and read below: a query left to start by itself starts with the others.
  const answers = useQueries({ queries: asked.map((one) => ({ ...stateQuery(one, cluster), enabled: false })) });
  useEffect(() => {
    let here = true;
    void readEach(client, asked, cluster, opened, () => here);
    return () => {
      here = false;
    };
  }, [client, asked, cluster, opened]);
  return new Map(
    asked.map((one, i): [string, ExtraAnswer] => {
      const answer = answers[i];
      if (answer === undefined || isOld(answer, opened)) return [one.key, {}];
      // One whose refresh failed says so: its last answer may no longer hold.
      if (answer.isError) return [one.key, { error: answer.error }];
      return [one.key, answer.data === undefined ? {} : { state: answer.data }];
    }),
  );
}

/** How bad an answer is, or nothing while it is not known or has nothing to judge. */
export function levelOfExtra(answer: ExtraAnswer | undefined): Level | undefined {
  return answer?.error === undefined ? answer?.state?.level : 'unknown';
}

const stateQuery = (one: Asked, cluster: string) => ({
  queryKey: ['extension-home', one.key, cluster] as const,
  queryFn: ({ signal }: { signal: AbortSignal }) => inTime(one, cluster, signal),
  retry: false,
});

/** The extra's state, or an error once its time is up; its requests are dropped then. */
async function inTime(one: Asked, cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  const reading = new AbortController();
  const drop = (): void => {
    reading.abort();
  };
  signal.addEventListener('abort', drop);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      reject(new Error(`No answer in ${String(STATE_LIMIT_MS / 1000)} seconds`));
      drop();
    }, STATE_LIMIT_MS);
  });
  try {
    return await Promise.race([one.home(cluster, reading.signal), late]);
  } finally {
    clearTimeout(timer);
    signal.removeEventListener('abort', drop);
  }
}

/** Whether an answer was already too old when the page opened. */
const isOld = (last: { dataUpdatedAt: number; errorUpdatedAt: number }, opened: number): boolean => opened - Math.max(last.dataUpdatedAt, last.errorUpdatedAt) >= STATE_STALE_MS;

async function readEach(client: QueryClient, asked: readonly Asked[], cluster: string, opened: number, here: () => boolean): Promise<void> {
  for (const one of asked) {
    if (!here()) return;
    const query = stateQuery(one, cluster);
    const last = client.getQueryState(query.queryKey);
    if (last !== undefined && last.fetchStatus !== 'fetching' && !isOld(last, opened)) continue;
    // Its tile says a failure.
    await client.fetchQuery({ ...query, staleTime: 0 }).catch(() => undefined);
  }
}
