import type { UseQueryResult } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { Mark, OldAnswer, Pending, Pill, btnSecondary } from '@kubetower/ui';

import { CnpgProblem, type Lag, type ReplicaLag } from './data';
import { seconds } from './parts';
import { Problem } from './states';

/**
 * The replication lag of each standby, read when the button is pressed: one
 * fixed psql query run in the primary (`extras/cnpg/lag.go`). Never on load,
 * never on an interval. Each way it can give nothing is its own pill - a
 * refusal, a missing psql, a timeout, a cut or unreadable answer - and none is
 * drawn as 0 s; a lag Postgres did not report is a dash.
 */
export function LagButton({ lag, started, onRead }: { lag: UseQueryResult<Lag>; started: boolean; onRead: () => void }): ReactNode {
  return (
    <button
      type="button"
      className={btnSecondary}
      onClick={onRead}
      disabled={lag.isFetching}
      data-lag-read=""
      title="Run one fixed read-only psql query in the primary's postgres container, as you (create pods/exec)"
    >
      {lag.isFetching ? 'Reading…' : started ? 'Read again' : 'Read lag'}
    </button>
  );
}

/** What the read is at, over the instances: old, refused, failed, or of nobody. */
export function LagState({ lag }: { lag: UseQueryResult<Lag> }): ReactNode {
  return (
    <div className="flex flex-col gap-1 px-3 not-empty:py-1.5">
      <OldAnswer query={lag} />
      {lag.data !== undefined ? (
        lag.data.replicas.length === 0 ? (
          <p className="text-xs text-muted" title="The primary streams to no standby">
            no standby streaming
          </p>
        ) : null
      ) : lag.isError ? (
        <LagProblem error={lag.error} />
      ) : (
        <Pending what="the lag" compact />
      )}
    </div>
  );
}

function Figure({ label, hint, v }: { label: string; hint: string; v: number | undefined }): ReactNode {
  return (
    <span className="flex items-baseline gap-1" title={v === undefined ? 'Not measured: Postgres reported no lag, nothing was replayed lately' : hint}>
      <span className={v === undefined ? 'text-muted' : 'text-fg'}>{v === undefined ? '—' : seconds(v)}</span>
      <span className="text-2xs text-muted">{label}</span>
    </span>
  );
}

/** One standby's three lags, and what it does where it does not stream or is waited for. */
export function LagFigures({ r }: { r: ReplicaLag }): ReactNode {
  const said = [...(r.state === 'streaming' ? [] : [r.state]), ...(r.sync === '' || r.sync === 'async' ? [] : [r.sync])].join(' · ');
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 tabular-nums" data-lag-replica={r.name}>
      {said === '' ? null : (
        <span className="flex items-center gap-1.5 text-fg">
          {r.state === 'streaming' ? null : <Mark level="warn" size={11} />}
          {said}
        </span>
      )}
      <Figure label="replay" hint="Primary flushed WAL until the standby replayed it" v={r.replay} />
      <Figure label="flush" hint="Until the standby flushed it to disk" v={r.flush} />
      <Figure label="write" hint="Until the standby wrote it" v={r.write} />
    </span>
  );
}

/** What each failure of the read is called: one pill, the sentence on hover. */
const WORD: Readonly<Record<string, { label: string; tone?: 'warn' | 'bad' }>> = {
  exec_forbidden: { label: 'Refused: no exec on the primary', tone: 'warn' },
  read_only: { label: 'Read-only cluster', tone: 'warn' },
  exec_unreviewed: { label: 'Not reviewed: try again', tone: 'warn' },
  no_psql: { label: 'No psql in the image', tone: 'warn' },
  exec_timed_out: { label: 'Timed out', tone: 'bad' },
  exec_busy: { label: 'Busy: try again', tone: 'warn' },
  lag_truncated: { label: 'Answer cut', tone: 'bad' },
  lag_unreadable: { label: 'Answer unreadable', tone: 'bad' },
  lag_query_failed: { label: 'psql failed', tone: 'bad' },
  exec_failed: { label: 'Could not run', tone: 'bad' },
  no_primary: { label: 'No primary', tone: 'warn' },
};

function LagProblem({ error }: { error: unknown }): ReactNode {
  const word = error instanceof CnpgProblem ? WORD[error.code] : undefined;
  if (word === undefined || !(error instanceof CnpgProblem)) return <Problem error={error} />;
  return (
    <div className="flex items-center gap-2" data-lag-problem={error.code} role="alert">
      <Pill tone={word.tone} title={error.detail === undefined ? error.message : `${error.message} ${error.detail}`}>
        {word.label}
      </Pill>
      <span className="sr-only">{error.message}</span>
    </div>
  );
}
