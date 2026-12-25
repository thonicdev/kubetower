import { useQuery } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import { FilterTile, OldAnswer, Pending, Pill, Tile, TileGrid, focusRing, useDeclarePageFacts, type TileTone } from '@kubetower/ui';

import { ReadyRing, Topology } from '../cnpg/parts';
import type { Instance } from '../cnpg/data';
import { inventoryQuery, type Deployment, type Health, type Inventory, type PodNode } from './data';
import { ExternalTile, ProblemNotice, instanceHref, inventoryHref, serviceHref } from './parts';
import { mainMember, modeOf } from './tiles';

/**
 * The Redis viewer's inventory, at `/c/:cluster/x/redis`, drawn as the
 * Postgres (CNPG) page is: a row of tiles that each filter, then **one tile
 * per Redis or Valkey deployment** with its health, its engine and version,
 * its ready ring and its topology.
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

export const HEALTH_LABEL: Readonly<Record<Health, string>> = {
  healthy: 'Healthy',
  degraded: 'Degraded',
  down: 'Down',
  unknown: 'Unknown',
};

export const HEALTH_TONE: Readonly<Record<Health, TileTone | undefined>> = {
  healthy: 'ok',
  degraded: 'warn',
  down: 'bad',
  unknown: undefined,
};

const HEALTH_HINT: Readonly<Record<Health, string>> = {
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
      <header className="flex flex-wrap items-center gap-2">
        <h1 className="text-xl font-medium">Redis</h1>
        {scope === '' ? null : (
          <>
            <Pill neutral="muted">{scope}</Pill>
            <span className="flex-1" />
            <Link to={inventoryHref(cluster, '')} className={`text-xs text-accent underline ${focusRing}`}>
              All namespaces
            </Link>
          </>
        )}
      </header>
      <OldAnswer query={inventory} />
      {inventory.data !== undefined ? (
        <Board cluster={cluster} data={inventory.data} />
      ) : inventory.isError ? (
        <ProblemNotice error={inventory.error} onRetry={() => void inventory.refetch()} />
      ) : (
        <Pending what="the Redis and Valkey deployments" />
      )}
    </div>
  );
}

type Row = { namespace: string; d: Deployment };

function Board({ cluster, data }: { cluster: string; data: Inventory }): ReactNode {
  const [params, setParams] = useSearchParams();
  const raw = params.get('show') ?? 'all';
  const filter: Filter = (FILTERS as readonly string[]).includes(raw) ? (raw as Filter) : 'all';
  const rows: Row[] = data.namespaces.flatMap((ns) => ns.deployments.map((d) => ({ namespace: ns.name, d })));
  const external = data.external ?? [];
  const floor = data.complete ? '' : '≥ ';

  if (rows.length === 0 && external.length === 0) {
    return (
      <section className="flex flex-col gap-2" data-state="empty">
        <p className="rounded-lg border border-line bg-panel px-4 py-3 text-sm" title="Service ports named redis or valkey, or numbered 6379">
          No Redis{data.scope === '' ? '' : ` in ${data.scope}`}
          {data.complete ? '' : ' you may read'}.
        </p>
        <Notes data={data} />
      </section>
    );
  }

  const choose = (f: Filter) => () => {
    const next = new URLSearchParams(params);
    if (f === 'all' || f === filter) next.delete('show');
    else next.set('show', f);
    setParams(next, { replace: true });
  };
  const count = (f: Filter) => rows.filter((r) => matches(r.d, f)).length;
  const tile = (f: Filter, label: string, tone: TileTone | undefined, hint: string) => {
    const n = count(f);
    return (
      <FilterTile
        key={f}
        data-filter={f}
        data-count={String(n)}
        count={`${floor}${String(n)}`}
        label={label}
        tone={n === 0 && f !== 'all' ? undefined : tone}
        pressed={filter === f}
        onClick={choose(f)}
        hint={hint}
      />
    );
  };
  const list = rows.filter((r) => matches(r.d, filter));

  return (
    <>
      <TileGrid density="compact" label="Filter the deployments">
        {tile('all', 'Deployments', undefined, 'Every Redis and Valkey deployment')}
        {tile('degraded', 'Degraded', 'warn', HEALTH_HINT.degraded)}
        {tile('down', 'Down', 'bad', HEALTH_HINT.down)}
        {count('unknown') > 0 || filter === 'unknown' ? tile('unknown', 'Unknown', undefined, HEALTH_HINT.unknown) : null}
        {count('redis') > 0 || filter === 'redis' ? tile('redis', 'Redis', undefined, 'Only Redis') : null}
        {count('valkey') > 0 || filter === 'valkey' ? tile('valkey', 'Valkey', undefined, 'Only Valkey') : null}
      </TileGrid>
      <Notes data={data} />
      {list.length === 0 ? (
        <p className="text-sm text-muted" data-none="">
          No match.
        </p>
      ) : (
        <TileGrid label="Redis deployments">
          {list.map(({ namespace, d }) => (
            <DeploymentTile key={d.key} cluster={cluster} scope={data.scope} namespace={namespace} deployment={d} />
          ))}
        </TileGrid>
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

const NODE_STATE: Readonly<Record<PodNode['state'], Instance['state']>> = {
  ready: 'healthy',
  notready: 'failed',
  unknown: 'unknown',
};

const NODE_WORD: Readonly<Record<PodNode['state'], string>> = {
  ready: 'ready',
  notready: 'not ready',
  unknown: 'not read',
};

/** The topology's discs: the primary on top when a Service says which pod it
 *  is; a lone server drawn as one. */
function instancesOf(d: Deployment): Instance[] {
  const alone = d.nodes.length === 1;
  return d.nodes.map((n) => ({ name: n.name, role: n.role === 'primary' || alone ? 'primary' : 'replica', state: NODE_STATE[n.state] }));
}

function nodeWords(d: Deployment) {
  return (i: Instance): string => {
    const n = d.nodes.find((x) => x.name === i.name);
    return `${n?.role ?? 'pod'}, ${NODE_WORD[n?.state ?? 'unknown']}`;
  };
}

/**
 * One deployment: its health and its engine and version as pills, the mode
 * when it is not a single server, the namespace and the primary; the ready
 * ring and the topology. The tile opens the member that answers for it.
 */
export function DeploymentTile({
  cluster,
  scope,
  namespace,
  deployment: d,
}: {
  cluster: string;
  scope: string;
  namespace: string;
  deployment: Deployment;
}): ReactNode {
  const main = mainMember(d);
  const door = main?.doors[0];
  const mode = modeOf(d, {}).value;
  const engine = d.engine === undefined || d.engine === '' ? undefined : d.version === undefined || d.version === '' ? d.engine : `${d.engine} ${d.version}`;
  const detail = [namespace, d.primary === undefined || d.primary === '' ? '' : `primary ${d.primary}`].filter((p) => p !== '').join(' · ');
  return (
    <Tile
      data-deployment={d.key}
      data-health={d.health}
      data-engine={d.engine ?? ''}
      title={d.name}
      tone={HEALTH_TONE[d.health]}
      {...(door === undefined || main?.reachable !== true
        ? {}
        : { to: instanceHref(cluster, door, scope), openLabel: `Open ${d.name} (${door.service}:${door.port})` })}
      badges={
        <>
          <Pill tone={HEALTH_TONE[d.health]} neutral="muted" title={HEALTH_HINT[d.health]}>
            {HEALTH_LABEL[d.health]}
          </Pill>
          {engine === undefined ? null : (
            <Pill neutral="muted" title={d.engineFrom === 'chart' ? `Chart ${d.chart ?? ''}` : d.image}>
              {engine}
            </Pill>
          )}
          {mode === 'replication' || mode === 'sentinel' || mode === 'cluster' ? <Pill neutral="muted">{mode}</Pill> : null}
        </>
      }
      detail={detail}
    >
      {d.total === 0 ? undefined : (
        <div className="flex items-center gap-3">
          {/* A pod not read has no readiness: no ready count drawn, only its grey disc. */}
          {d.health === 'unknown' || d.nodes.some((n) => n.state === 'unknown') ? null : <ReadyRing ready={d.ready} expected={d.total} />}
          <Topology instances={instancesOf(d)} describe={nodeWords(d)} />
        </div>
      )}
    </Tile>
  );
}
