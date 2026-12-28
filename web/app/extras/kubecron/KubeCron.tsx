import { useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { Link, useLocation, useParams, useSearchParams } from 'react-router';
import {
  HEAD_ROW,
  ListHead,
  ListView,
  Mark,
  Pill,
  ROW,
  TABLE,
  bodyCell,
  btnSecondary,
  focusRing,
  formatClock,
  headCell,
  rank,
  useDeclarePageFacts,
  type Level,
  type ListPart,
} from '@kubetower/ui';

import { backHere, boardQuery, type BoardAnswer, type Board, type CronJob, type Outcome } from './data';
import { duration, moment, relative, VERDICT } from './format';
import { STATE_FILTERS, type StateFilter } from './calendar';
import { Dial } from './Dial';
import { CollectorNotice } from './InstallCollector';
import { PageHeatmap, type Filters } from './PageHeatmap';

/**
 * KubeCron, at `/c/:cluster/x/kubecron`: is anything failing to run that should
 * be running.
 *
 * The question the console's CronJobs list cannot answer. That list shows the
 * schedule and how long ago each job fired; whether that is *late* depends on
 * the expression, so this page leads with what is not on time, each count at
 * its head a filter (`?show=`), and keeps the raw figures beside it. The verdict stays on this page, whole with the history it is
 * read beside, and is not copied into the console's own lists.
 *
 * Nothing here changes a cluster. Suspend, resume and trigger are the
 * console's, on the CronJob's own drawer, behind its confirmation.
 */
export function KubeCron(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'KubeCron' });
  const options = boardQuery(cluster);
  const answer = useQuery(options);
  const list = useQuery({ ...options, select: listOf });
  const board = answer.data?.board;
  const [params, setParams] = useSearchParams();
  const state = params.get('state');
  const filters: Filters = {
    ns: params.get('ns') ?? undefined,
    cronJob: params.get('cronjob') ?? undefined,
    state: STATE_FILTERS.includes(state as StateFilter) ? (state as StateFilter) : 'all',
    day: params.get('day') ?? undefined,
    log: params.get('log') ?? undefined,
  };
  const onChange = (changes: Partial<Record<keyof Filters, string | undefined>>) =>
    setParams((p) => {
      const next = new URLSearchParams(p);
      for (const [key, value] of Object.entries(changes)) {
        const name = key === 'cronJob' ? 'cronjob' : key;
        if (value === undefined) next.delete(name);
        else next.set(name, value);
      }
      return next;
    });

  const show = params.get('show') ?? '';
  const choose = (key: string) =>
    setParams((p) => {
      const next = new URLSearchParams(p);
      if (key === '') next.delete('show');
      else next.set('show', key);
      return next;
    });
  // A count is what pressing it would show: what the namespace and the CronJob leave.
  const rows = answer.data === undefined || (answer.data.list.state !== 'ok' && answer.data.list.state !== 'empty') ? undefined : narrowed(answer.data.list.items, filters);

  return (
    <div className="flex flex-col gap-4 p-4">
      {/* On a phone the counts have the width, under the name and the button. */}
      <div className="relative flex items-start gap-2">
        <div className="min-w-0 flex-1 max-sm:[&_h1]:pr-22">
          {rows === undefined ? (
            <h1 className="text-xl font-medium">KubeCron</h1>
          ) : (
            <ListHead
              title="KubeCron"
              noun="CronJobs"
              one="CronJob"
              total={rows.length}
              floor={board?.complete === false}
              calm={rows.every((r) => r.verdict === 'ok' && r.history?.failing !== true) ? 'on time' : undefined}
              parts={parts(rows)}
              picked={show}
              onPick={choose}
            />
          )}
        </div>
        <button
          type="button"
          onClick={() => void answer.refetch()}
          disabled={answer.isFetching}
          className={`${btnSecondary} max-sm:absolute max-sm:top-0 max-sm:right-0`}
        >
          {answer.isFetching ? 'Reading…' : 'Refresh'}
        </button>
      </div>

      {board === undefined ? null : <Summary cluster={cluster} board={board} />}
      {board?.complete === false && board.note !== undefined ? <Incomplete note={board.note} /> : null}

      <PageHeatmap cluster={cluster} filters={filters} onChange={onChange} />

      <ListView query={list} what="the CronJobs">
        {(items) => <CronJobs rows={narrowed(items, filters).filter((r) => shown(r, show))} cluster={cluster} />}
      </ListView>
    </div>
  );
}

function listOf(answer: BoardAnswer): BoardAnswer['list'] {
  return answer.list;
}

/** The heatmap's namespace and CronJob filters, applied to the list too. */
function narrowed(rows: readonly CronJob[], f: Filters): readonly CronJob[] {
  return rows.filter((r) => (f.ns === undefined || r.namespace === f.ns) && (f.cronJob === undefined || `${r.namespace}/${r.name}` === f.cronJob));
}

/** What the head counts, each a filter on the list. */
const SHOWS: readonly { key: string; level: Level; label: string; of: (r: CronJob) => boolean }[] = [
  { key: 'missed', level: 'bad', label: 'Missed', of: (r) => r.verdict === 'missed' },
  { key: 'failing', level: 'bad', label: 'Failing', of: (r) => r.history?.failing === true },
  { key: 'unknown', level: 'unknown', label: 'Cannot say', of: (r) => r.verdict === 'unknown' },
  { key: 'active', level: 'busy', label: 'Running now', of: (r) => r.activeCount > 0 },
  { key: 'suspended', level: 'off', label: 'Suspended', of: (r) => r.suspended },
];

const parts = (rows: readonly CronJob[]): ListPart[] => SHOWS.map(({ key, level, label, of }) => ({ key, level, label, count: rows.filter(of).length }));

/** An address that asks for what this page does not know finds nothing, and the head has the way out. */
const shown = (r: CronJob, show: string): boolean => show === '' || SHOWS.find((s) => s.key === show)?.of(r) === true;

/** What the counts were read from, for the tooltip: the history's span and
 *  how the collector was reached. */
function summaryHint(board: Board): string | undefined {
  const c = board.collector;
  const parts = c.state === 'ok' ? [board.history.detail, c.source] : c.state === 'absent' ? ['No collector: verdicts from the CronJobs themselves'] : [];
  const text = parts.filter((p): p is string => p !== undefined && p !== '').join(' ');
  return text === '' ? undefined : text;
}

/** When it was read, and what of it was not. A collector that is not read is
 *  said here, with the way to its settings. */
function Summary({ cluster, board }: { cluster: string; board: Board }): ReactNode {
  return (
    <section aria-label="Summary" title={summaryHint(board)} className="-mt-3 flex flex-col gap-1 text-xs text-muted">
      <p className="tabular-nums">read at {formatClock(board.collectedAt)}</p>
      {board.collector.state === 'ok' ? null : <CollectorNotice cluster={cluster} state={board.collector} />}
      {board.retained.ok ? null : <p className="text-warn">{board.retained.detail}</p>}
    </section>
  );
}

function Incomplete({ note }: { note: string }): ReactNode {
  return (
    <div role="status" data-complete="false" className="rounded-lg border border-line bg-panel-2 p-3 text-sm">
      <p className="font-medium text-warn">Incomplete list</p>
      <p className="mt-1 text-muted">{note}</p>
    </div>
  );
}

export function VerdictPill({ cronJob }: { cronJob: CronJob }): ReactNode {
  const v = VERDICT[cronJob.verdict];
  return (
    <span className="flex flex-col gap-0.5">
      <span className="flex items-center gap-1">
        <Pill tone={v.tone} title={v.title}>
          {v.word}
        </Pill>
        {cronJob.history?.failing === true ? (
          <Pill tone="bad" title="The last three finished runs failed. One success clears it.">
            Failing
          </Pill>
        ) : null}
        {cronJob.activeCount > 1 ? (
          <Pill tone="warn" title="More than one run is in flight at once: the job takes longer than its own period.">
            overlapping
          </Pill>
        ) : null}
      </span>
      {cronJob.unresolved !== undefined ? <span className="text-xs text-muted">{cronJob.unresolved}</span> : null}
      {cronJob.lateMs !== undefined ? (
        <span className="text-xs text-bad">due {duration(cronJob.lateMs)} ago</span>
      ) : null}
    </span>
  );
}

/** The collector's window, then how long the job takes. An empty cell means no
 *  collector answered for this CronJob, which is not "no failures". */
export function RunsCell({ cronJob }: { cronJob: CronJob }): ReactNode {
  const h = cronJob.history;
  return (
    <span className="flex flex-col gap-0.5">
      {h === undefined ? <span className="text-muted">—</span> : <OutcomeLine outcome={h} />}
      <span className="flex flex-wrap gap-1 text-xs text-muted">
        {h?.avgDurationMs !== undefined ? <span>avg {duration(h.avgDurationMs)}</span> : null}
        {h?.maxDurationMs !== undefined ? <span>· max {duration(h.maxDurationMs)}</span> : null}
        {cronJob.runs.slice(0, 3).map((r) => (
          <span key={r.name} data-run-class={r.class ?? ''} className={RUN_TONE[r.class ?? ''] ?? 'text-muted'} title={`${r.name}: ${r.status}`}>
            {r.durationMs === undefined ? r.status : duration(r.durationMs)}
          </span>
        ))}
      </span>
    </span>
  );
}

const RUN_TONE: Readonly<Record<string, string>> = { ok: 'text-ok', bad: 'text-bad', warn: 'text-warn' };

function OutcomeLine({ outcome }: { outcome: Outcome }): ReactNode {
  const tone = outcome.failed === 0 ? 'ok' : outcome.failed === outcome.runs ? 'bad' : 'warn';
  return (
    <span className="flex flex-wrap items-center gap-x-1.5">
      <Pill tone={tone} title="Over the collector's 7-day window. The denominator matters: 4 failures in 4 609 runs is noise, 3 in 5 is broken.">
        {outcome.failed} of {outcome.runs} failed
      </Pill>
      {outcome.lastFailure !== undefined ? (
        <span data-last-failure="" className="text-xs whitespace-nowrap text-muted">
          last {relative(outcome.lastFailure)}
        </span>
      ) : null}
    </span>
  );
}

/** One thing to know about a CronJob: its word, and why on hover. */
interface Said {
  key: string;
  level: Level;
  word: string;
  hint: string;
}

/** What is not calm about a CronJob, the gravest first. Of one that is on time, nothing. */
export function saidOf(r: CronJob): Said[] {
  const all: Said[] = [
    ...(r.verdict === 'missed' ? [{ key: 'missed', level: 'bad' as const, word: r.lateMs === undefined ? 'Missed' : `Missed, due ${duration(r.lateMs)} ago`, hint: VERDICT.missed.title }] : []),
    ...(r.history?.failing === true ? [{ key: 'failing', level: 'bad' as const, word: 'Failing', hint: 'The last three finished runs failed. One success clears it.' }] : []),
    ...(r.activeCount > 1 ? [{ key: 'overlapping', level: 'warn' as const, word: 'Overlapping', hint: 'More than one run is in flight at once: the job takes longer than its own period.' }] : []),
    ...(r.activeCount === 1 ? [{ key: 'running', level: 'busy' as const, word: 'Running', hint: 'One run is in flight.' }] : []),
    ...(r.verdict === 'unknown' ? [{ key: 'unknown', level: 'unknown' as const, word: 'Cannot say', hint: VERDICT.unknown.title }] : []),
    ...(r.suspended ? [{ key: 'suspended', level: 'off' as const, word: 'Suspended', hint: VERDICT.suspended.title }] : []),
  ];
  return all.sort((a, b) => rank(a.level) - rank(b.level));
}

/** Worst first: what is said about it, then what failed in the window, then the rest. */
export function worstFirst(rows: readonly CronJob[]): CronJob[] {
  const place = (r: CronJob): number => {
    const first = saidOf(r).find((s) => s.level !== 'busy');
    if (first?.level === 'off') return 20;
    return first !== undefined ? rank(first.level) : (r.history?.failed ?? 0) > 0 ? 10 : 15;
  };
  return [...rows].sort((a, b) => place(a) - place(b));
}

function Words({ of, small = false }: { of: readonly Said[]; small?: boolean }): ReactNode {
  const first = of[0];
  if (first === undefined) return null;
  return (
    <span className={`flex items-start gap-1.5 ${small ? 'text-xs' : ''}`} data-said={first.level}>
      <span className={`flex shrink-0 items-center ${small ? 'h-4' : 'h-5'}`}>
        <Mark level={first.level} size={11} />
      </span>
      <span className="whitespace-normal">
        {of.map((s, i) => (
          <span key={s.key} title={s.hint}>
            {i === 0 ? '' : ' · '}
            {s.word}
          </span>
        ))}
      </span>
    </span>
  );
}

/** How long it takes, then the runs the cluster itself still holds. */
function Took({ cronJob }: { cronJob: CronJob }): ReactNode {
  const h = cronJob.history;
  const runs = cronJob.runs.slice(0, 3);
  if (h?.avgDurationMs === undefined && runs.length === 0) return null;
  return (
    <>
      {h?.avgDurationMs === undefined ? null : (
        <span title="Average, longest">
          {duration(h.avgDurationMs)}, {duration(h.maxDurationMs ?? h.avgDurationMs)}
        </span>
      )}
      {runs.length === 0 ? null : (
        <span className="flex flex-wrap gap-x-2">
          {runs.map((r) => (
            <span key={r.name} data-run-class={r.class ?? ''} title={`${r.name}: ${r.status}`} className="flex items-center gap-1">
              {r.class === 'bad' || r.class === 'warn' ? <Mark level={r.class} size={9} /> : null}
              {r.durationMs === undefined ? r.status : duration(r.durationMs)}
            </span>
          ))}
        </span>
      )}
    </>
  );
}

/** Rows drawn at once; "Show more" adds as many again. */
export const PAGE_ROWS = 100;

/** On a phone the table has the name, the next firing and the failures; the
 *  rest is under the name, so nothing scrolls sideways. */
const COLUMN = 'hidden @xl:table-cell';
const UNDER = 'block text-2xs text-muted @xl:hidden';
/** How long it takes has its own column where there is room for it. */
const ROOM = 'hidden @4xl:table-cell';

function CronJobs({ rows, cluster }: { rows: readonly CronJob[]; cluster: string }): ReactNode {
  // The CronJob's ← returns here, with the filters as they are.
  const back = backHere(useLocation());
  const [limit, setLimit] = useState(PAGE_ROWS);
  if (rows.length === 0) {
    return (
      <p role="status" data-state="empty" className="text-xs text-muted">
        No match
      </p>
    );
  }
  const drawn = worstFirst(rows).slice(0, limit);
  return (
    <section aria-label="CronJobs" className="flex flex-col gap-2">
      <div className="@container overflow-x-auto rounded-lg border border-line">
        <table aria-label="CronJobs on this cluster, worst first" className={`${TABLE} w-full`} data-rows={String(drawn.length)}>
          <thead className="bg-panel">
            <tr className={HEAD_ROW}>
              <th className={`${headCell()} max-w-0 truncate`}>CronJob</th>
              <th className={`${headCell()} ${COLUMN}`}>Schedule</th>
              <th className={`${headCell()} ${COLUMN}`}>State</th>
              <th className={headCell()}>Next</th>
              <th className={`${headCell()} ${COLUMN}`}>Last</th>
              <th className={headCell()} title="Over the collector's 7-day window">
                Failed<span className="hidden @xl:inline">, 7 days</span>
              </th>
              <th className={`${headCell()} ${ROOM}`}>Average, longest</th>
            </tr>
          </thead>
          <tbody>
            {drawn.map((r) => (
              <Row key={`${r.namespace}/${r.name}`} cronJob={r} cluster={cluster} back={back} />
            ))}
          </tbody>
        </table>
      </div>
      {drawn.length >= rows.length ? null : (
        <button type="button" onClick={() => setLimit((n) => n + PAGE_ROWS)} className={`self-start ${btnSecondary}`}>
          Show more ({rows.length - drawn.length})
        </button>
      )}
    </section>
  );
}

function Row({ cronJob: r, cluster, back }: { cronJob: CronJob; cluster: string; back: Record<string, unknown> }): ReactNode {
  const said = saidOf(r);
  const h = r.history;
  // Only when it lags the last firing: a job that fires hourly and last
  // succeeded yesterday is failing, not idle.
  const lagging = r.lastSuccessfulTime !== undefined && r.lastScheduleTime !== undefined && r.lastSuccessfulTime < r.lastScheduleTime;
  const last = r.lastScheduleTime === undefined ? 'never' : relative(r.lastScheduleTime);
  const ok = lagging && r.lastSuccessfulTime !== undefined ? `ok ${relative(r.lastSuccessfulTime)}` : undefined;
  return (
    <tr className={ROW} data-cronjob={`${r.namespace}/${r.name}`}>
      <td className={`${bodyCell()} min-w-16 whitespace-normal wrap-anywhere @max-2xs:min-w-26`}>
        <span className="flex items-center gap-2.5 @max-2xs:flex-col @max-2xs:items-start @max-2xs:gap-1">
          <Dial cronJob={r} />
          <span className="min-w-0">
            <Link
              data-name=""
              to={`/c/${encodeURIComponent(cluster)}/x/kubecron/${encodeURIComponent(r.namespace)}/${encodeURIComponent(r.name)}`}
              state={back}
              className={`font-medium underline-offset-2 hover:underline ${focusRing}`}
            >
              {r.name}
            </Link>
            <span className="block text-2xs text-muted">{r.namespace}</span>
            <span data-narrow="schedule" className={UNDER}>
              <code className="font-mono">{r.schedule}</code> {r.timeZone}
            </span>
            <span data-narrow="last" className={UNDER}>
              fired {last}
              {ok === undefined ? null : `, ${ok}`}
            </span>
            {h?.avgDurationMs === undefined && r.runs.length === 0 ? null : (
              <span data-under="took" className="block text-2xs text-muted @4xl:hidden">
                <Took cronJob={r} />
              </span>
            )}
            <span data-narrow-state="" className="block @xl:hidden">
              <Words of={said} small />
              {r.unresolved === undefined ? null : <span className="block text-2xs text-muted">{r.unresolved}</span>}
            </span>
          </span>
        </span>
      </td>
      <td className={`${bodyCell()} ${COLUMN}`}>
        <code className="font-mono text-xs">{r.schedule}</code>
        {r.timeZone === undefined ? null : <span className="block text-2xs text-muted">{r.timeZone}</span>}
      </td>
      <td className={`${bodyCell()} ${COLUMN}`}>
        <Words of={said} />
        {r.unresolved === undefined ? null : <span className="block max-w-64 text-2xs whitespace-normal text-muted">{r.unresolved}</span>}
      </td>
      <td className={`${bodyCell()} tabular-nums`}>
        {r.nextAt === undefined ? (
          <span className="text-muted">—</span>
        ) : r.suspended ? (
          <span data-next="suspended" className="text-muted" title={`Suspended; would be ${moment(r.nextAt)}`}>
            —
          </span>
        ) : (
          <span title={moment(r.nextAt)}>{relative(r.nextAt)}</span>
        )}
      </td>
      <td className={`${bodyCell()} ${COLUMN} text-muted tabular-nums`}>
        {last}
        {ok === undefined ? null : <span className="block text-2xs">{ok}</span>}
      </td>
      <td className={`${bodyCell()} tabular-nums @max-2xs:whitespace-normal`}>
        {h === undefined ? (
          <span className="text-muted" title="No collector answered for it">
            —
          </span>
        ) : (
          <>
            <span data-failed={h.failed} className={h.failed > 0 ? 'font-semibold' : 'text-muted'}>
              {h.failed} of {h.runs}
            </span>
            {h.lastFailure === undefined ? null : (
              <span data-last-failure="" className="block text-2xs whitespace-nowrap text-muted @max-2xs:whitespace-normal">
                last {relative(h.lastFailure)}
              </span>
            )}
          </>
        )}
      </td>
      <td className={`${bodyCell()} ${ROOM} text-muted tabular-nums`}>
        <Took cronJob={r} />
      </td>
    </tr>
  );
}

/**
 * A suspended CronJob fires nothing, so its next occurrence is not drawn as
 * one: "would be" and muted, kept because somebody about to resume it wants
 * to know when it would fire (scheduled.go computes it on purpose).
 */
export function NextWhenSuspended({ at }: { at: string }): ReactNode {
  return (
    <span className="flex flex-col text-muted" title="spec.suspend is true: nothing fires until it is resumed.">
      <span>none, suspended</span>
      <span className="text-xs">would be {moment(at)}</span>
    </span>
  );
}
