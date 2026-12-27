import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { ListHead, OldAnswer, Pending, TILES, Tower, TowerTile, Windowed, rank, useDeclarePageFacts, useUrlParameter, type Level, type TileFact, type Trouble } from '@kubetower/ui';

import { CnpgProblem, clusterHref, overviewQuery, type Overview, type Summary } from './data';
import { backupSays, clusterLevel, clusterSays, healthLevel, instanceLevel } from './figures';
import { HEALTH_LABEL, instanceWords, major, until } from './parts';
import { Problem, Sources } from './states';

/**
 * The Postgres (CNPG) page: each CloudNativePG cluster as a small tile, a
 * plate for each of its instances, the ones that need a look first.
 *
 * Read from `GET /x/{cluster}/cnpg/`, again every 30 s while the page is open
 * and the browser tab visible.
 */

/** The filters, as the head and the address name them. */
export const FILTERS = ['degraded', 'switchover', 'progressing', 'healthy', 'archive', 'backupFailed', 'certExpired', 'backup', 'certs', 'none'] as const;
export type Filter = '' | (typeof FILTERS)[number];

export function matches(s: Summary, f: Filter): boolean {
  switch (f) {
    case 'degraded':
      return s.health === 'degraded' || s.health === 'failing';
    case 'archive':
      return s.archive.state === 'failing';
    case 'backupFailed':
      return s.backup.state === 'failing';
    case 'backup':
      return s.backup.late;
    case 'certExpired':
      return s.certs.state === 'bad';
    case 'certs':
      return s.certs.state === 'warn' || s.certs.state === 'bad';
    case 'none':
      return s.backup.state === 'none';
    case '':
      return true;
    default:
      return s.health === f;
  }
}

const TITLE = 'Postgres (CNPG)';

const keyOf = (s: Summary) => `${s.namespace}/${s.name}`;

export function CnpgPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: TITLE });
  const query = useQuery(overviewQuery(cluster));
  // Not installed, or not asked yet: there is no population to give a figure of.
  const absent = query.error instanceof CnpgProblem && query.error.kind === 'absent';
  return (
    <div className="flex flex-col gap-2 p-4" data-cnpg-page="" aria-busy={query.isFetching}>
      {query.data !== undefined ? (
        <Board overview={query.data} cluster={cluster} old={query.isError} stale={<OldAnswer query={query} />} />
      ) : (
        <>
          {query.isError && !absent ? <ListHead title={TITLE} noun="clusters" one="cluster" total={null} /> : <h1 className="text-xl font-medium">{TITLE}</h1>}
          {query.isError ? <Problem error={query.error} onRetry={() => void query.refetch()} /> : <Pending what="CloudNativePG's clusters" />}
        </>
      )}
    </div>
  );
}

function Board({ overview: o, cluster, old, stale }: { overview: Overview; cluster: string; old: boolean; stale: ReactNode }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const filter: Filter = (FILTERS as readonly string[]).includes(raw) ? (raw as Filter) : '';
  const now = Date.parse(o.now);
  const part = (key: Exclude<Filter, ''>, level: Level, label: string) => ({ key, level, label, count: o.clusters.filter((s) => matches(s, key)).length });
  // As bad as each other, the one whose instances fail comes before the one whose archive does: it is what the head counts.
  const list = o.clusters.filter((s) => matches(s, filter)).sort((a, b) => rank(clusterLevel(a)) - rank(clusterLevel(b)) || rank(healthLevel(a)) - rank(healthLevel(b)) || keyOf(a).localeCompare(keyOf(b)));
  const bare = o.complete && o.clusters.length > 1 && o.clusters.every((s) => s.backup.state === 'none');
  return (
    <>
      <ListHead
        title={TITLE}
        noun="clusters"
        one="cluster"
        total={o.clusters.length}
        floor={!o.complete}
        calm={o.clusters.every((s) => clusterLevel(s) === 'ok') ? 'healthy' : undefined}
        parts={[
          part('degraded', 'bad', 'Degraded'),
          part('archive', 'bad', 'Archive failing'),
          part('backupFailed', 'bad', 'Backup failed'),
          part('certExpired', 'bad', 'Cert expired'),
          part('backup', 'warn', `Backup > ${o.staleAfterHours === 24 ? '1 day' : `${String(o.staleAfterHours)} h`}`),
          part('certs', 'warn', `Certs < ${String(o.certWarnDays)} days`),
          part('switchover', 'busy', 'Switchover'),
          part('progressing', 'busy', 'In progress'),
          part('healthy', 'ok', 'Healthy'),
          { ...part('none', 'off', bare ? 'None backed up' : 'Not backed up'), all: bare },
        ]}
        picked={filter}
        onPick={setShow}
      />
      {stale}
      <Sources overview={o} />
      {o.clusters.length === 0 ? (
        <p className="rounded-lg border border-line bg-panel px-4 py-3 text-sm" data-empty="">
          No Postgres cluster{o.complete ? '' : ' you may read'}.
        </p>
      ) : list.length === 0 ? (
        <p className="text-sm text-muted" data-none="">
          No match.
        </p>
      ) : (
        <Windowed items={list} key={filter}>
          {(shown) => (
            <ul className={TILES} aria-label="Postgres clusters">
              {shown.map((s) => (
                <li key={keyOf(s)} className="min-w-0" data-cluster-card={keyOf(s)} data-level={clusterLevel(s)}>
                  <TowerTile
                    to={clusterHref(cluster, s.namespace, s.name)}
                    name={s.name}
                    sub={s.namespace}
                    drawing={<Tower plates={instances(s).map(instanceLevel)} old={old} />}
                    troubles={troubles(s, now)}
                    facts={facts(s, now, bare)}
                    title={about(s, now)}
                  />
                </li>
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

/** The primary first: the top of its tower. */
const instances = (s: Summary) => [...s.instances].sort((a, b) => Number(b.role === 'primary') - Number(a.role === 'primary'));

const cap = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);

/** What is wrong with a cluster. A late backup is said by its age among the facts, and here where nothing else is wrong. */
function troubles(s: Summary, now: number): Trouble[] {
  const all: Trouble[] = [];
  if (s.health !== 'healthy') all.push({ level: healthLevel(s), word: HEALTH_LABEL[s.health], more: clusterSays(s) });
  if (s.archive.state === 'failing') all.push({ level: 'bad', word: 'WAL archive failing', more: s.archive.message });
  if (s.backup.state === 'failing') all.push({ level: 'bad', word: 'Backup failed', more: s.backup.message });
  if (s.certs.earliest !== undefined && (s.certs.state === 'warn' || s.certs.state === 'bad')) all.push({ level: s.certs.state, word: `Certs ${until(s.certs.earliest, now)}` });
  if (s.backup.state === 'never') all.push({ level: 'warn', word: 'No backup yet' });
  if (s.backup.state === 'late' && all.length === 0) all.push({ level: 'warn', word: 'Late backup' });
  return all;
}

/** The line of facts. Where no cluster is backed up the head says it once, and the certificates have its place. */
function facts(s: Summary, now: number, bare: boolean): TileFact[] {
  const version = major(s.image);
  const said = ['failing', 'never'].includes(s.backup.state);
  return [
    { key: 'ready', text: `${String(s.ready)}/${String(s.expected)} ready`, strong: true },
    ...(bare
      ? s.certs.state === 'ok' && s.certs.earliest !== undefined
        ? [{ key: 'certs', text: `certs ${until(s.certs.earliest, now)}` }]
        : []
      : said
        ? []
        : [{ key: 'backup', text: backupSays(s, now), strong: s.backup.late }]),
    ...(version === undefined ? [] : [{ key: 'version', text: `PG ${version}` }]),
  ];
}

/** The tooltip: all that the tile leaves out or cuts. */
function about(s: Summary, now: number): string {
  return [
    keyOf(s),
    ...troubles(s, now).map((t) => (t.more === undefined || t.more === '' ? t.word : `${t.word}: ${t.more}`)),
    ...instances(s).map((i) => `${i.name}: ${instanceWords(i)}`),
    cap(backupSays(s, now)),
    { ok: 'WAL archived', failing: '', pending: 'WAL archive pending', none: 'No WAL archive' }[s.archive.state],
    s.certs.earliest === undefined ? '' : `Certs ${until(s.certs.earliest, now)}`,
  ]
    .filter((line) => line !== '')
    .join('\n');
}
