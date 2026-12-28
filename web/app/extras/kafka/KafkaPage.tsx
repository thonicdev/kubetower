import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { ListHead, Pending, TILES, Tower, TowerTile, Windowed, rank, useDeclarePageFacts, useUrlParameter, type Level, type TileFact, type Trouble } from '@kubetower/ui';

import { KafkaProblem, clusterHref, overviewQuery, type Overview, type Summary } from './data';
import { clusterLevel } from './figures';
import { HEALTH_LABEL, count } from './parts';
import { Notes, Problem, Stale, cutNote, noteOf } from './states';

/** The Kafka Explorer: each Kafka cluster as a small tile, a plate for each of
 *  its brokers, the ones that need a look first. */

const FILTERS = ['notReady', 'paused', 'unknown', 'ready', 'warnings'] as const;
type Filter = '' | (typeof FILTERS)[number];

export function matches(s: Summary, f: Filter): boolean {
  return f === '' || (f === 'warnings' ? s.warnings.length > 0 : s.health === f);
}

const keyOf = (s: Summary) => `${s.namespace}/${s.name}`;

const TITLE = <h1 className="text-xl font-medium">Kafka Explorer</h1>;

/** Not installed: there was nothing to read, which is not a read that failed. */
const isAbsent = (error: unknown): boolean => error instanceof KafkaProblem && error.kind === 'absent';

export function KafkaPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Kafka Explorer' });
  const query = useQuery(overviewQuery(cluster));
  return (
    <div className="flex flex-col gap-2 p-4" data-kafka-page="" aria-busy={query.isFetching}>
      {query.data !== undefined ? (
        <Board overview={query.data} cluster={cluster} old={query.isError} stale={<Stale query={query} />} />
      ) : (
        <>
          {query.isError ? (
            <>
              {isAbsent(query.error) ? TITLE : <ListHead title="Kafka Explorer" noun="clusters" one="cluster" total={null} />}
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
  const part = (key: Exclude<Filter, ''>, level: Level, label: string) => ({ key, level, label, count: o.clusters.filter((s) => matches(s, key)).length });
  const list = o.clusters
    .filter((s) => matches(s, filter))
    .sort((a, b) => rank(clusterLevel(a)) - rank(clusterLevel(b)) || keyOf(a).localeCompare(keyOf(b)));
  return (
    <>
      <ListHead
        title="Kafka Explorer"
        noun="clusters"
        one="cluster"
        total={o.clusters.length}
        floor={!o.complete}
        calm={o.clusters.every((s) => clusterLevel(s) === 'ok') ? 'ready' : undefined}
        parts={[
          part('notReady', 'bad', HEALTH_LABEL.notReady),
          part('warnings', 'warn', 'With warnings'),
          part('unknown', 'unknown', HEALTH_LABEL.unknown),
          part('paused', 'off', HEALTH_LABEL.paused),
          part('ready', 'ok', HEALTH_LABEL.ready),
        ]}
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
      ) : (
        <Windowed items={list} key={filter}>
          {(shown) => (
            <ul className={TILES} aria-label="Kafka clusters">
              {shown.map((s) => (
                <li key={keyOf(s)} className="min-w-0" data-kafka-card={keyOf(s)} data-level={clusterLevel(s)}>
                  <TowerTile to={clusterHref(cluster, s.namespace, s.name)} name={s.name} sub={s.namespace} drawing={<Tower plates={plates(s)} old={old} />} troubles={troubles(s)} facts={facts(s)} title={about(s)} />
                </li>
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

/** A plate for each broker. How many there are is all the list knows, so no broker is blamed for the state of its cluster. */
function plates(s: Summary): Level[] {
  if (s.brokers === null) return ['unknown'];
  return Array.from({ length: s.brokers }, () => (s.health === 'paused' ? 'off' : 'ok'));
}

/** How many warnings a tile names. */
const NAMED = 2;

function troubles(s: Summary): Trouble[] {
  const more = s.warnings.length - NAMED;
  return [
    ...(s.health === 'ready' ? [] : [{ level: clusterLevel(s), word: HEALTH_LABEL[s.health], more: s.reason }]),
    ...s.warnings.slice(0, NAMED).map((word): Trouble => ({ level: 'warn', word })),
    ...(more > 0 ? [{ level: 'warn' as const, word: `+${String(more)} ${more === 1 ? 'warning' : 'warnings'}` }] : []),
    ...(s.cut === undefined ? [] : [{ level: 'warn' as const, word: 'Partial', more: cutNote(s) }]),
  ];
}

const many = (n: number | null, one: string): string => `${count(n)} ${n === 1 ? one : `${one}s`}`;

const facts = (s: Summary): TileFact[] => [
  { key: 'brokers', text: many(s.brokers, 'broker'), strong: true },
  ...(s.version === undefined ? [] : [{ key: 'version', text: s.version, title: `Kafka ${s.version}` }]),
];

/** The tooltip: all that the tile leaves out or cuts. */
const about = (s: Summary): string =>
  [
    keyOf(s),
    s.health === 'ready' ? undefined : [HEALTH_LABEL[s.health], s.reason].filter((t) => t !== undefined).join(': '),
    ...s.warnings,
    cutNote(s),
    [many(s.brokers, 'broker'), many(s.controllers, 'controller'), many(s.cut?.includes('listeners') === true ? null : s.listeners.length, 'listener')].join(', '),
    s.version === undefined ? undefined : `Kafka ${s.version}`,
  ]
    .filter((line) => line !== undefined)
    .join('\n');
