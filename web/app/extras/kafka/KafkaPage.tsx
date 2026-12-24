import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { FilterTile, LIST_PAGE, Pending, Pill, Tile, TileGrid, Windowed, useDeclarePageFacts, useUrlParameter } from '@kubetower/ui';

import { clusterHref, overviewQuery, type Overview, type Summary } from './data';
import { HEALTH_TONE, HealthPill, count } from './parts';
import { Notes, Problem, Stale, cutNote, noteOf } from './states';

/** The Kafka Explorer: one card per Kafka cluster, the ones that need a look first. */

const FILTERS = ['all', 'notReady', 'warnings'] as const;
type Filter = (typeof FILTERS)[number];

export function matches(s: Summary, f: Filter): boolean {
  return f === 'all' || (f === 'notReady' ? s.health !== 'ready' : s.warnings.length > 0);
}

export function KafkaPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Kafka Explorer' });
  const query = useQuery(overviewQuery(cluster));
  return (
    <div className="flex flex-col gap-4 p-4" data-kafka-page="" aria-busy={query.isFetching}>
      <h1 className="text-xl font-medium">Kafka Explorer</h1>
      <Stale query={query} />
      {query.data !== undefined ? (
        <Board overview={query.data} cluster={cluster} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="the Kafka clusters" />
      )}
    </div>
  );
}

function Board({ overview, cluster }: { overview: Overview; cluster: string }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const filter: Filter = (FILTERS as readonly string[]).includes(raw) ? (raw as Filter) : 'all';
  const notes = [overview.complete ? undefined : (overview.note ?? 'The list was cut short.'), noteOf('Node pools', overview.pools)];
  if (overview.clusters.length === 0) {
    return (
      <>
        <p className="rounded-lg border border-line bg-panel px-4 py-3 text-sm" data-empty="">
          No Kafka cluster{overview.complete ? '' : ' you may read'}.
        </p>
        <Notes notes={notes} />
      </>
    );
  }
  const floor = overview.complete ? '' : '≥ ';
  const tile = (f: Filter, label: string, tone: 'bad' | 'warn' | undefined) => {
    const n = overview.clusters.filter((s) => matches(s, f)).length;
    return (
      <FilterTile
        key={f}
        data-filter={f}
        count={`${n > 0 ? floor : ''}${String(n)}`}
        label={label}
        tone={n === 0 ? undefined : tone}
        pressed={filter === f}
        onClick={() => setShow(f === 'all' || f === filter ? '' : f)}
      />
    );
  };
  const list = overview.clusters.filter((s) => matches(s, filter));
  return (
    <>
      <TileGrid density="compact" label="Filter the clusters">
        {tile('all', 'Clusters', undefined)}
        {tile('notReady', 'Not ready', 'bad')}
        {tile('warnings', 'Warnings', 'warn')}
      </TileGrid>
      <Notes notes={notes} />
      {list.length === 0 ? (
        <p className="text-sm text-muted">No match.</p>
      ) : (
        <Windowed items={list} key={`${filter}-${String(LIST_PAGE)}`}>
          {(shown) => (
            <TileGrid label="Kafka clusters">
              {shown.map((s) => (
                <Card key={`${s.namespace}/${s.name}`} s={s} cluster={cluster} />
              ))}
            </TileGrid>
          )}
        </Windowed>
      )}
    </>
  );
}

function Card({ s, cluster }: { s: Summary; cluster: string }): ReactNode {
  return (
    <Tile
      data-kafka-card={`${s.namespace}/${s.name}`}
      title={s.name}
      to={clusterHref(cluster, s.namespace, s.name)}
      tone={HEALTH_TONE[s.health]}
      badges={
        <>
          <HealthPill health={s.health} reason={s.reason} />
          {s.version === undefined ? null : <Pill neutral="muted">Kafka {s.version}</Pill>}
          {s.warnings.length === 0 ? null : (
            <Pill tone="warn" title={s.warnings.join('\n')}>
              {s.warnings.length} {s.warnings.length === 1 ? 'warning' : 'warnings'}
            </Pill>
          )}
          {s.cut === undefined ? null : (
            <Pill tone="warn" title={cutNote(s)}>
              Partial
            </Pill>
          )}
        </>
      }
      detail={s.namespace}
    >
      <dl className="flex gap-4 text-xs text-muted">
        <Figure one="broker" n={s.brokers} />
        <Figure one="controller" n={s.controllers} />
        <Figure one="listener" n={s.cut?.includes('listeners') === true ? null : s.listeners.length} />
      </dl>
    </Tile>
  );
}

function Figure({ one, n }: { one: string; n: number | null }): ReactNode {
  return (
    <div className="flex flex-row-reverse items-baseline gap-1">
      <dt>{n === 1 ? one : `${one}s`}</dt>
      <dd className="text-sm font-medium text-fg tabular-nums">{count(n)}</dd>
    </div>
  );
}
