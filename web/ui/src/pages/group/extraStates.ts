import { useQueries, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useState } from 'react';

import type { Extension, ExtensionState } from '../../extension';
import type { Level } from '../../figures/level';
import { useShell } from '../../shell/ShellContext';
import { STATE_LIMIT_MS } from './secondRead';

/** How long an extra's state is served before it is read again. */
export const STATE_STALE_MS = 5 * 60_000;

/** A state this near its time is read with those that are due, so that one round reads them all. */
const DUE_SOON_MS = 60_000;

/** Longer than any round, each extra taking all of its time: past it, the computer slept. */
const SLEPT_MS = 2 * STATE_STALE_MS;

/** What an extra answered. Neither a state nor an error: it is being read, or waits for its turn. */
export interface ExtraAnswer {
  state?: ExtensionState;
  error?: unknown;
}

export type ExtraAnswers = ReadonlyMap<string, ExtraAnswer>;

type Asked = Extension & { home: NonNullable<Extension['home']> };

/** One round of reads, of the states that are due. The first shows no answer already too old; `again` is one made while the page stays open. */
interface Round {
  at: number;
  again: boolean;
}

/**
 * The state of each of these extras that has one to give, by its key. Read one
 * after another, never together: opening the page costs a cluster no more than
 * one extra's page at a time. Those that read the whole cluster come last, and
 * none holds the next more than half a minute.
 *
 * Each is read again about five minutes after its own read, while the tab is seen.
 * An answer stands until the next one comes, and `before` is what they all were
 * as the round began: an order made from it moves no tile until the round ends.
 * A tab seen again after more than that is as a page just opened: what it had is
 * too old to be given.
 */
export function useExtraStates(cluster: string, keys: readonly string[]): { states: ExtraAnswers; before: ExtraAnswers | undefined } {
  const { extensions } = useShell();
  const client = useQueryClient();
  const [round, setRound] = useState<Round>(() => ({ at: Date.now(), again: false }));
  const [held, setHeld] = useState<ExtraAnswers>();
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
    let ended: number | undefined;
    let due = Infinity;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const next = (): void => {
      if (document.visibilityState !== 'visible') return;
      // A computer that slept wakes with the tab in sight, and answers of hours ago.
      if (ended === undefined || Date.now() - ended >= SLEPT_MS) {
        setRound({ at: Date.now(), again: false });
        return;
      }
      setHeld(new Map(asked.map((one) => [one.key, given(client.getQueryState<ExtensionState>(stateQuery(one, cluster).queryKey))])));
      setRound({ at: Date.now(), again: true });
    };
    const seen = (): void => {
      if (document.visibilityState === 'visible' && Date.now() >= due) setRound({ at: Date.now(), again: false });
    };
    document.addEventListener('visibilitychange', seen);
    void readEach(client, asked, cluster, round, () => here).then(() => {
      if (!here) return;
      setHeld(undefined);
      if (sleptIn(round)) {
        // What was read before the sleep is too old by now: a new round, at once if the tab is seen.
        due = 0;
        seen();
        return;
      }
      ended = Date.now();
      due = Math.min(...asked.map((one) => dueAt(client.getQueryState(stateQuery(one, cluster).queryKey), Date.now())));
      if (due !== Infinity) timer = setTimeout(next, due - ended);
    });
    return () => {
      here = false;
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', seen);
    };
  }, [client, asked, cluster, round]);
  const states = new Map(
    asked.map((one, i): [string, ExtraAnswer] => {
      const answer = answers[i];
      const last = held?.get(one.key);
      if (last !== undefined && (answer === undefined || readAt(answer) < round.at)) return [one.key, last];
      return [one.key, answer === undefined || isOld(answer, round.at) ? {} : given(answer)];
    }),
  );
  return { states, before: held };
}

/** What a read gave. One whose refresh failed says so: its last answer may no longer hold. */
function given(answer: { status: string; data: ExtensionState | undefined; error: unknown } | undefined): ExtraAnswer {
  if (answer?.status === 'error') return { error: answer.error };
  return answer?.data === undefined ? {} : { state: answer.data };
}

/** How bad an answer is, or nothing while it is not known or has nothing to judge. */
export function levelOfExtra(answer: ExtraAnswer | undefined): Level | undefined {
  return answer?.error === undefined ? answer?.state?.level : 'unknown';
}

const stateQuery = (one: Asked, cluster: string) => ({
  queryKey: ['extension-home', one.key, cluster] as const,
  queryFn: ({ signal }: { signal: AbortSignal }) => inTime(one, cluster, signal),
  retry: false,
  // Without a network the read fails and its tile says so. It would wait for one otherwise, and the round with it.
  networkMode: 'always' as const,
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

const sleptIn = (round: Round): boolean => Date.now() - round.at >= SLEPT_MS;

const readAt = (last: { dataUpdatedAt: number; errorUpdatedAt: number }): number => Math.max(last.dataUpdatedAt, last.errorUpdatedAt);

/** When a state is to be read again. One whose read was dropped is as one just read. */
const dueAt = (last: { dataUpdatedAt: number; errorUpdatedAt: number } | undefined, now: number): number =>
  (last === undefined || readAt(last) === 0 ? now : readAt(last)) + STATE_STALE_MS;

/** Whether an answer was already too old when the round began. */
const isOld = (last: { dataUpdatedAt: number; errorUpdatedAt: number }, at: number): boolean => at - readAt(last) >= STATE_STALE_MS;

async function readEach(client: QueryClient, asked: readonly Asked[], cluster: string, round: Round, here: () => boolean): Promise<void> {
  for (const one of asked) {
    if (!here() || sleptIn(round)) return;
    const query = stateQuery(one, cluster);
    const last = client.getQueryState(query.queryKey);
    const read = last !== undefined && last.fetchStatus !== 'fetching' && !isOld(last, round.again ? round.at + DUE_SOON_MS : round.at);
    if (read) continue;
    // Its tile says a failure.
    await client.fetchQuery({ ...query, staleTime: 0 }).catch(() => undefined);
  }
}
