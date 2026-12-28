import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import { ListHead, OldAnswer, Pending, Pill, TILES, TileGrid, TowerTile, Windowed, focusRing, rank, useDeclarePageFacts, useUrlParameter, type TileFact, type Trouble } from '@kubetower/ui';

import { inventoryQuery, type Deployment, type Health, type Inventory } from './data';
import { HEALTH_LEVEL, Modules, modules } from './figures';
import { ExternalTile, ProblemNotice, instanceHref, inventoryHref, serviceHref } from './parts';
import { mainMember, modeOf } from './tiles';

/**
 * The Redis viewer's inventory, at `/c/:cluster/x/redis`, drawn as the
 * Postgres and Kafka lists are: a head whose counts filter, then **one tile per
 * Redis or Valkey deployment**, those in trouble first, with a memory module for
 * each server pod, what is wrong, its engine and version.
 *
 * **It opens no connection.** Everything here is read from the API server
 * through the route - Services, EndpointSlices, pods and their images - again
 * every 30 s while the page is open and the browser tab visible. What the
 * server itself says (memory, keys, clients, replication) is the instance
 * page's, one click away.
 */

/** The filters, as the tiles and the address name them. */
export const FILTERS = ['all', 'degraded', 'down', 'unknown', 'redis', 'valkey'] as const;
export type Filter = (typeof FILTERS)[number];

export const REFRESH_MS = 30_000;

const WORD: Readonly<Record<Health, string>> = { healthy: 'Healthy', degraded: 'Degraded', down: 'Down', unknown: 'Not read' };

const HINT: Readonly<Record<Health, string>> = {
  healthy: 'Every server pod is ready',
  degraded: 'Some server pods are not ready',
  down: 'No server pod is ready',
  unknown: 'Its pods could not be read',
};

export function matches(d: Deployment, f: Filter): boolean {
  switch (f) {
    case 'degraded':
    case 'down':
    case 'unknown':
      return d.health === f;
    case 'redis':
      return d.engine === 'Redis';
    case 'valkey':
      return d.engine === 'Valkey';
    default:
      return true;
  }
}

export function RedisViewer(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  const [params] = useSearchParams();
  const scope = (params.get('ns') ?? '').trim();
  useDeclarePageFacts({ title: 'Redis viewer' });
  const inventory = useQuery({ ...inventoryQuery(cluster, scope), refetchInterval: REFRESH_MS, refetchIntervalInBackground: false });

  return (
    <div className="flex flex-col gap-4 p-4" data-redis-page="" aria-busy={inventory.isFetching}>
      {inventory.data !== undefined ? (
        <Board cluster={cluster} data={inventory.data} old={inventory.isError} stale={<OldAnswer query={inventory} />} />
      ) : inventory.isError ? (
        <>
          {TITLE}
          <Scope cluster={cluster} scope={scope} />
          <ProblemNotice error={inventory.error} onRetry={() => void inventory.refetch()} />
        </>
      ) : (
        <>
          {TITLE}
          <Scope cluster={cluster} scope={scope} />
          <Pending what="the Redis and Valkey deployments" />
        </>
      )}
    </div>
  );
}

const TITLE = <h1 className="text-xl font-medium">Redis</h1>;

/** The one namespace the page is about, and the way back to all of them. */
function Scope({ cluster, scope }: { cluster: string; scope: string }): ReactNode {
  return scope === '' ? null : (
    <p className="flex flex-wrap items-center gap-2" data-scope={scope}>
      <Pill neutral="muted">{scope}</Pill>
      <Link to={inventoryHref(cluster, '')} className={`text-xs text-accent underline ${focusRing}`}>
        All namespaces
      </Link>
    </p>
  );
}

type Row = { namespace: string; d: Deployment };

function Board({ cluster, data, old, stale }: { cluster: string; data: Inventory; old: boolean; stale: ReactNode }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const filter: Filter = (FILTERS as readonly string[]).includes(raw) ? (raw as Filter) : 'all';
  const rows: Row[] = data.namespaces.flatMap((ns) => ns.deployments.map((d) => ({ namespace: ns.name, d })));
  const external = data.external ?? [];
  const part = (key: Filter, label: string) => ({ key, label, count: rows.filter((r) => matches(r.d, key)).length });
  // The gravest first; as the route answered them, by namespace then by name, within a state.
  const list = rows.filter((r) => matches(r.d, filter)).sort((a, b) => rank(HEALTH_LEVEL[a.d.health]) - rank(HEALTH_LEVEL[b.d.health]));

  return (
    <>
      <ListHead
        title="Redis"
        noun="deployments"
        one="deployment"
        total={rows.length}
        floor={!data.complete}
        calm={rows.every((r) => r.d.health === 'healthy') ? 'healthy' : undefined}
        parts={[
          { ...part('down', WORD.down), level: 'bad' },
          { ...part('degraded', WORD.degraded), level: 'warn' },
          { ...part('unknown', WORD.unknown), level: 'unknown' },
          part('redis', 'Redis'),
          part('valkey', 'Valkey'),
        ]}
        picked={filter === 'all' ? '' : filter}
        onPick={setShow}
      />
      <Scope cluster={cluster} scope={data.scope} />
      {stale}
      <Notes data={data} />
      {rows.length === 0 && external.length === 0 ? (
        <p className="rounded-lg border border-line bg-panel px-4 py-3 text-sm" title="Service ports named redis or valkey, or numbered 6379" data-state="empty">
          No Redis{data.scope === '' ? '' : ` in ${data.scope}`}
          {data.complete ? '' : ' you may read'}.
        </p>
      ) : list.length === 0 ? (
        filter === 'all' ? null : (
          <p className="text-sm text-muted" data-none="">
            No match.
          </p>
        )
      ) : (
        <Windowed items={list} key={filter}>
          {(shown) => (
            <ul className={TILES} aria-label="Redis deployments">
              {shown.map(({ namespace, d }) => (
                <li key={d.key} className="min-w-0" data-deployment={d.key} data-health={d.health} data-engine={d.engine ?? ''}>
                  <DeploymentTile cluster={cluster} scope={data.scope} namespace={namespace} deployment={d} old={old} />
                </li>
              ))}
            </ul>
          )}
        </Windowed>
      )}
      {external.length === 0 || filter !== 'all' ? null : (
        <TileGrid label="Outside the cluster">
          {external.map((door) => (
            <ExternalTile key={`${door.namespace}/${door.service}`} door={door} to={`${serviceHref(cluster, door.namespace, door.service)}?tab=x.redis.backend`} />
          ))}
        </TileGrid>
      )}
    </>
  );
}

/** The notes under the tiles: a list cut short, and every read that was refused or failed. */
function Notes({ data }: { data: Inventory }): ReactNode {
  const notes: string[] = [];
  if (!data.complete) notes.push(`Incomplete list${data.note === undefined || data.note === '' ? '' : `: ${data.note}`}`);
  if (data.slicesNote !== undefined && data.slicesNote !== '') notes.push(data.slicesNote);
  for (const n of data.podsNotes ?? []) notes.push(n);
  if (notes.length === 0) return null;
  return (
    <ul className="flex flex-col gap-0.5 text-xs text-warn" data-notes="">
      {notes.map((n) => (
        <li key={n}>{n.charAt(0).toUpperCase() + n.slice(1)}</li>
      ))}
    </ul>
  );
}

/** How many pods a tile names. */
const NAMED = 2;

function troubles(d: Deployment): Trouble[] {
  if (d.health === 'healthy') return [];
  const off = d.nodes.filter((n) => n.state === 'notready').map((n) => n.name);
  const named = off.length > NAMED + 1 ? `${off.slice(0, NAMED).join(', ')} and ${String(off.length - NAMED)} more` : off.join(', ');
  const more = d.health === 'unknown' ? undefined : d.total === 0 ? 'no pod' : named === '' ? undefined : `${named} not ready`;
  return [{ level: HEALTH_LEVEL[d.health], word: WORD[d.health], more }];
}

const engineOf = (d: Deployment): string => [d.engine, d.version].filter((t) => t !== undefined && t !== '').join(' ');
const primaryOf = (d: Deployment): string => (d.nodes.length > 1 ? (d.primary ?? '') : '');

function facts(d: Deployment): TileFact[] {
  // A pod not read has no readiness: how many there are, and no count of those ready.
  const unread = d.health === 'unknown' || d.nodes.some((n) => n.state === 'unknown');
  const mode = modeOf(d, {}).value;
  return [
    ...(d.total === 0 ? [] : [{ key: 'ready', text: unread ? `${String(d.total)} ${d.total === 1 ? 'pod' : 'pods'}` : `${String(d.ready)}/${String(d.total)} ready`, strong: true }]),
    ...(engineOf(d) === '' ? [] : [{ key: 'engine', text: engineOf(d), title: d.engineFrom === 'chart' ? `Chart ${d.chart ?? ''}` : d.image }]),
    ...(['replication', 'sentinel', 'cluster'].includes(mode) ? [{ key: 'mode', text: mode }] : []),
    ...(primaryOf(d) === '' ? [] : [{ key: 'primary', text: `primary ${primaryOf(d)}` }]),
  ];
}

/** The tooltip: all that the tile leaves out or cuts. */
const about = (namespace: string, d: Deployment): string =>
  [`${namespace}/${d.name}`, `${WORD[d.health]}: ${HINT[d.health].toLowerCase()}`, ...d.nodes.filter((n) => n.state !== 'ready').slice(0, 10).map((n) => `${n.name}: ${n.state === 'notready' ? 'not ready' : 'not read'}`)].join('\n');

/** One deployment. The tile opens the member that answers for it, where one can be reached. */
function DeploymentTile({ cluster, scope, namespace, deployment: d, old }: { cluster: string; scope: string; namespace: string; deployment: Deployment; old: boolean }): ReactNode {
  const main = mainMember(d);
  const door = main?.doors[0];
  return (
    <TowerTile
      to={door === undefined || main?.reachable !== true ? undefined : instanceHref(cluster, door, scope)}
      name={d.name}
      sub={namespace}
      drawing={<Modules levels={modules(d)} old={old} />}
      troubles={troubles(d)}
      facts={facts(d)}
      title={about(namespace, d)}
    />
  );
}
