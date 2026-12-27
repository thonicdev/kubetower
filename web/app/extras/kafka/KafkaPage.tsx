import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useParams } from 'react-router';
import { Field, Mark, Pending, Pill, StateHead, Windowed, focusRing, rank, useDeclarePageFacts, useUrlParameter } from '@kubetower/ui';

import { KafkaProblem, clusterHref, overviewQuery, type Overview, type Summary } from './data';
import { ClusterScene, clusterLevel } from './figures';
import { HEALTH_LABEL, HealthPill, count } from './parts';
import { Notes, Problem, Stale, cutNote, noteOf } from './states';

/** The Kafka Explorer: each Kafka cluster as a deck with its brokers on it, the
 *  ones that need a look first and larger. */

const FILTERS = ['notReady', 'paused', 'unknown', 'ready', 'warnings'] as const;
type Filter = '' | (typeof FILTERS)[number];

export function matches(s: Summary, f: Filter): boolean {
  return f === '' || (f === 'warnings' ? s.warnings.length > 0 : s.health === f);
}

/** How many clusters that need a look are drawn large, and from how many calm
 *  ones on they are one cell and one line each. */
const LOUD = 6;
const MANY = 12;

const keyOf = (s: Summary) => `${s.namespace}/${s.name}`;

const TITLE = <h1 className="text-sm font-medium text-muted">Kafka Explorer</h1>;

/** Not installed: there was nothing to read, which is not a read that failed. */
const isAbsent = (error: unknown): boolean => error instanceof KafkaProblem && error.kind === 'absent';

export function KafkaPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Kafka Explorer' });
  const query = useQuery(overviewQuery(cluster));
  return (
    <div className="flex flex-col gap-5 p-4" data-kafka-page="" aria-busy={query.isFetching}>
      {query.data !== undefined ? (
        <Board overview={query.data} cluster={cluster} old={query.isError} stale={<Stale query={query} />} />
      ) : (
        <>
          {query.isError ? (
            <>
              {isAbsent(query.error) ? TITLE : <StateHead title="Kafka Explorer" noun="clusters" parts={null} picked="" onPick={() => {}} />}
              <Problem error={query.error} onRetry={() => void query.refetch()} />
            </>
          ) : (
            <>
              {TITLE}
              <Pending what="the Kafka clusters" />
            </>
          )}
        </>
      )}
    </div>
  );
}

function Board({ overview: o, cluster, old, stale }: { overview: Overview; cluster: string; old: boolean; stale: ReactNode }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const filter: Filter = (FILTERS as readonly string[]).includes(raw) ? (raw as Filter) : '';
  const n = (f: Filter) => o.clusters.filter((s) => matches(s, f)).length;
  const list = o.clusters
    .filter((s) => matches(s, filter))
    .sort((a, b) => rank(clusterLevel(a)) - rank(clusterLevel(b)) || keyOf(a).localeCompare(keyOf(b)));
  const loud = list.filter((s) => ['bad', 'warn'].includes(clusterLevel(s))).slice(0, LOUD);
  const rest = list.slice(loud.length);
  return (
    <>
      <StateHead
        title="Kafka Explorer"
        noun="clusters"
        one="cluster"
        floor={!o.complete}
        parts={[
          { key: 'notReady', level: 'bad', label: HEALTH_LABEL.notReady, count: n('notReady') },
          { key: 'paused', level: 'off', label: HEALTH_LABEL.paused, count: n('paused') },
          { key: 'unknown', level: 'unknown', label: HEALTH_LABEL.unknown, count: n('unknown') },
          { key: 'ready', level: 'ok', label: HEALTH_LABEL.ready, count: n('ready') },
        ]}
        extra={[{ key: 'warnings', level: 'warn', label: n('warnings') === 1 ? 'Warning' : 'Warnings', count: n('warnings') }]}
        picked={filter}
        onPick={setShow}
      />
      {stale}
      <Notes notes={[o.complete ? undefined : (o.note ?? 'The list was cut short.'), noteOf('Node pools', o.pools)]} />
      {o.clusters.length === 0 ? (
        <p className="rounded-lg border border-line bg-panel px-4 py-3 text-sm" data-empty="">
          No Kafka cluster{o.complete ? '' : ' you may read'}.
        </p>
      ) : list.length === 0 ? (
        <p className="text-sm text-muted">No match.</p>
      ) : null}
      {loud.length === 0 ? null : (
        <ul className={`grid gap-3 ${loud.length > 1 ? 'xl:grid-cols-2' : ''}`} aria-label="Kafka clusters that need a look">
          {loud.map((s) => (
            <li key={keyOf(s)} data-kafka-card={keyOf(s)} data-level={clusterLevel(s)}>
              <Loud s={s} to={clusterHref(cluster, s.namespace, s.name)} old={old} />
            </li>
          ))}
        </ul>
      )}
      {rest.length > MANY ? (
        <Field
          label="Every other Kafka cluster"
          old={old}
          groups={rest.map((s) => ({
            key: keyOf(s),
            label: s.name,
            sub: [s.namespace, HEALTH_LABEL[s.health], `${count(s.brokers)} ${s.brokers === 1 ? 'broker' : 'brokers'}`, ...warned(s)].join(', '),
            level: clusterLevel(s),
            to: clusterHref(cluster, s.namespace, s.name),
            cells: [{ key: 'cluster', level: clusterLevel(s), title: keyOf(s) }],
          }))}
        />
      ) : null}
      {rest.length === 0 ? null : (
        <Windowed items={rest} key={filter}>
          {(shown) => (
            <ul className={rest.length > MANY ? 'grid gap-x-3 gap-y-1 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4' : 'grid gap-3 sm:grid-cols-2 lg:grid-cols-3'} aria-label="Kafka clusters">
              {shown.map((s) => (
                <li key={keyOf(s)} className="min-w-0" data-kafka-card={keyOf(s)} data-level={clusterLevel(s)}>
                  {rest.length > MANY ? <Line s={s} to={clusterHref(cluster, s.namespace, s.name)} old={old} /> : <Card s={s} to={clusterHref(cluster, s.namespace, s.name)} old={old} />}
                </li>
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

function Loud({ s, to, old }: { s: Summary; to: string; old: boolean }): ReactNode {
  return (
    <Link
      to={to}
      className={`grid h-full grid-cols-1 items-center gap-4 rounded-2xl border bg-panel p-4 hover:bg-panel-2 sm:grid-cols-[auto_minmax(0,1fr)] ${clusterLevel(s) === 'bad' ? 'border-bad/60' : 'border-warn/60'} ${focusRing}`}
    >
      <span className="flex justify-center">
        <ClusterScene s={s} unit={26} old={old} />
      </span>
      <span className="flex min-w-0 flex-col gap-2">
        <Name s={s} large />
        {s.reason === undefined ? null : <span className="text-base">{s.reason}</span>}
        {s.warnings.map((w) => (
          <span key={w} className="flex items-start gap-2 text-sm text-muted">
            <span className="pt-1">
              <Mark level="warn" size={12} />
            </span>
            <span className="min-w-0 break-words">{w}</span>
          </span>
        ))}
        <Figures s={s} />
      </span>
    </Link>
  );
}

function Card({ s, to, old }: { s: Summary; to: string; old: boolean }): ReactNode {
  return (
    <Link to={to} className={`flex h-full flex-col gap-3 rounded-2xl border border-line bg-panel p-4 hover:bg-panel-2 ${focusRing}`}>
      <span className="flex h-28 items-end justify-center">
        <ClusterScene s={s} unit={18} old={old} />
      </span>
      <Name s={s} counted />
      <Figures s={s} />
    </Link>
  );
}

/** "2 warnings", or nothing: said on every card and line that does not list them. */
const warned = (s: Summary): string[] => (s.warnings.length === 0 ? [] : [`${String(s.warnings.length)} ${s.warnings.length === 1 ? 'warning' : 'warnings'}`]);

/** One line where there are many. */
function Line({ s, to, old }: { s: Summary; to: string; old: boolean }): ReactNode {
  const about = [s.namespace, `${count(s.brokers)} ${s.brokers === 1 ? 'broker' : 'brokers'}`, ...(s.version === undefined ? [] : [`Kafka ${s.version}`])].join(' · ');
  return (
    <Link to={to} title={[s.name, about, s.reason, ...s.warnings, cutNote(s)].filter((t) => t !== undefined).join('\n')} className={`flex h-14 items-center gap-2 rounded-lg px-2 hover:bg-panel ${focusRing}`}>
      <span className="flex w-14 shrink-0 justify-center">
        <ClusterScene s={s} unit={5} old={old} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5 text-sm font-medium">
          {clusterLevel(s) === 'ok' ? null : <Mark level={clusterLevel(s)} size={12} />}
          <span className="truncate">{s.name}</span>
          {s.health === 'ready' ? null : <span className="shrink-0 text-xs font-normal text-muted">{HEALTH_LABEL[s.health]}</span>}
        </span>
        <span className="flex gap-1.5 text-xs text-muted">
          {warned(s).map((w) => (
            <span key={w} className="flex shrink-0 items-center gap-1 text-fg" data-warned="">
              {clusterLevel(s) === 'warn' ? null : <Mark level="warn" size={11} />}
              {w}
            </span>
          ))}
          <span className="truncate">{about}</span>
        </span>
      </span>
    </Link>
  );
}

function Name({ s, large = false, counted = false }: { s: Summary; large?: boolean; /** Its warnings as a number, where nothing else lists them. */ counted?: boolean }): ReactNode {
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span className={`max-w-full truncate font-semibold ${large ? 'text-2xl' : 'text-lg'}`} title={s.name}>
        {s.name}
      </span>
      <span className="max-w-full truncate text-xs text-muted">{s.namespace}</span>
      {s.health === 'ready' ? null : <HealthPill health={s.health} reason={s.reason} />}
      {s.cut === undefined ? null : (
        <Pill tone="warn" title={cutNote(s)}>
          Partial
        </Pill>
      )}
      {(counted ? warned(s) : []).map((w) => (
        <span key={w} className="flex" data-warned="">
          <Pill tone="warn" title={s.warnings.join('\n')}>
            {w}
          </Pill>
        </span>
      ))}
    </span>
  );
}

function Figures({ s }: { s: Summary }): ReactNode {
  return (
    <span className="mt-auto flex flex-wrap items-baseline gap-x-4 gap-y-1 text-xs text-muted" data-figures="">
      <Figure one="broker" n={s.brokers} />
      <Figure one="controller" n={s.controllers} />
      <Figure one="listener" n={s.cut?.includes('listeners') === true ? null : s.listeners.length} />
      {s.version === undefined ? null : <span>Kafka {s.version}</span>}
    </span>
  );
}

function Figure({ one, n }: { one: string; n: number | null }): ReactNode {
  return (
    <span>
      <span className="text-base font-semibold text-fg tabular-nums">{count(n)}</span> {n === 1 ? one : `${one}s`}
    </span>
  );
}
