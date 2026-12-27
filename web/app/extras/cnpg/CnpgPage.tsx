import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useParams } from 'react-router';
import { Field, Mark, OldAnswer, Pending, StateHead, Windowed, focusRing, rank, useDeclarePageFacts, useUrlParameter, type Level } from '@kubetower/ui';

import { CnpgProblem, clusterHref, overviewQuery, type Overview, type Summary } from './data';
import { ClusterScene, backupSays, clusterLevel, clusterSays, healthLevel } from './figures';
import { ArchivePill, BackupPill, CertPill, HEALTH_LABEL, HealthPill, major, until } from './parts';
import { Problem, Sources } from './states';

/**
 * The Postgres (CNPG) page: each CloudNativePG cluster as its primary, its
 * replicas and its WAL archive, the ones that need a look first and larger.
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

/** How many clusters that need a look are drawn large, and from how many calm
 *  ones on they are one cell and one line each. */
const LOUD = 6;
const MANY = 12;

const keyOf = (s: Summary) => `${s.namespace}/${s.name}`;

export function CnpgPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: TITLE });
  const query = useQuery(overviewQuery(cluster));
  // Not installed, or not asked yet: there is no population to give a figure of.
  const absent = query.error instanceof CnpgProblem && query.error.kind === 'absent';
  return (
    <div className="flex flex-col gap-5 p-4" data-cnpg-page="" aria-busy={query.isFetching}>
      {query.data !== undefined ? (
        <Board overview={query.data} cluster={cluster} old={query.isError} stale={<OldAnswer query={query} />} />
      ) : (
        <>
          {query.isError && !absent ? <StateHead title={TITLE} noun="clusters" parts={null} picked="" onPick={() => {}} /> : <h1 className="text-sm font-medium text-muted">{TITLE}</h1>}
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
  const loud = list.filter((s) => clusterLevel(s) !== 'ok').slice(0, LOUD);
  const rest = list.slice(loud.length);
  const many = rest.length > MANY;
  const to = (s: Summary) => clusterHref(cluster, s.namespace, s.name);
  return (
    <>
      <StateHead
        title={TITLE}
        noun="clusters"
        one="cluster"
        floor={!o.complete}
        parts={[part('degraded', 'bad', 'Degraded'), part('switchover', 'busy', 'Switchover'), part('progressing', 'busy', 'In progress'), part('healthy', 'ok', 'Healthy')]}
        extra={[
          part('archive', 'bad', 'Archive failing'),
          part('backupFailed', 'bad', 'Backup failed'),
          part('certExpired', 'bad', 'Cert expired'),
          part('backup', 'warn', `Backup > ${o.staleAfterHours === 24 ? '1 day' : `${String(o.staleAfterHours)} h`}`),
          part('certs', 'warn', `Certs < ${String(o.certWarnDays)} days`),
          part('none', 'off', 'Not backed up'),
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
      ) : null}
      {loud.length === 0 ? null : (
        <ul className={`grid gap-3 ${loud.length > 1 ? 'xl:grid-cols-2' : ''}`} aria-label="Postgres clusters that need a look">
          {loud.map((s) => (
            <li key={keyOf(s)} className="min-w-0" data-cluster-card={keyOf(s)} data-level={clusterLevel(s)}>
              <Loud s={s} to={to(s)} now={now} old={old} />
            </li>
          ))}
        </ul>
      )}
      {many ? (
        <Field
          label="Every other Postgres cluster"
          old={old}
          groups={rest.map((s) => ({
            key: keyOf(s),
            label: s.name,
            sub: [s.namespace, HEALTH_LABEL[s.health], ...new Set([...wrong(s, now), backupSays(s, now)])].join(', '),
            level: clusterLevel(s),
            to: to(s),
            cells: [{ key: 'cluster', level: clusterLevel(s), title: keyOf(s) }],
          }))}
        />
      ) : null}
      {rest.length === 0 ? null : (
        <Windowed items={rest} key={filter}>
          {(shown) => (
            <ul className={many ? 'grid gap-x-3 gap-y-1 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4' : 'grid gap-3 sm:grid-cols-2 lg:grid-cols-3'} aria-label="Postgres clusters">
              {shown.map((s) => (
                <li key={keyOf(s)} className="min-w-0" data-cluster-card={keyOf(s)} data-level={clusterLevel(s)}>
                  {many ? <Line s={s} to={to(s)} now={now} old={old} /> : <Card s={s} to={to(s)} now={now} old={old} />}
                </li>
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

const EDGE: Readonly<Record<Level, string>> = { bad: 'border-bad/60', warn: 'border-warn/60', busy: 'border-line', unknown: 'border-line', off: 'border-line', ok: 'border-line' };

interface One {
  s: Summary;
  to: string;
  now: number;
  old: boolean;
}

function Loud({ s, to, now, old }: One): ReactNode {
  // What the archive and the backups answered, where one of them failed.
  const said = [s.archive.state === 'failing' ? s.archive.message : undefined, s.backup.state === 'failing' ? s.backup.message : undefined].filter((m) => m !== undefined && m !== '');
  return (
    <Link to={to} className={`grid h-full grid-cols-1 items-center gap-4 rounded-2xl border bg-panel p-4 hover:bg-panel-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] ${EDGE[clusterLevel(s)]} ${focusRing}`}>
      <span className="flex justify-center">
        <ClusterScene s={s} unit={19} old={old} />
      </span>
      <span className="flex min-w-0 flex-col gap-2">
        <Name s={s} large />
        <span className="text-base wrap-anywhere">{clusterSays(s)}</span>
        {said.map((m) => (
          <span key={m} className="flex items-start gap-2 text-sm text-muted">
            <span className="pt-1">
              <Mark level="bad" size={12} />
            </span>
            <span className="line-clamp-2 min-w-0 wrap-anywhere" title={m}>
              {m}
            </span>
          </span>
        ))}
        <Pills s={s} now={now} />
        <Figures s={s} />
      </span>
    </Link>
  );
}

function Card({ s, to, now, old }: One): ReactNode {
  return (
    <Link to={to} className={`flex h-full flex-col gap-3 rounded-2xl border bg-panel p-4 hover:bg-panel-2 ${EDGE[clusterLevel(s)]} ${focusRing}`}>
      <span className="flex h-28 items-end justify-center">
        <ClusterScene s={s} unit={12} old={old} />
      </span>
      <Name s={s} />
      <Pills s={s} now={now} />
      <Figures s={s} />
    </Link>
  );
}

/** What is wrong with a cluster beside its health, said on the line that has no room for its pills. */
function wrong(s: Summary, now: number): string[] {
  return [
    ...(s.archive.state === 'failing' ? ['archive failing'] : []),
    ...(s.backup.state === 'failing' || s.backup.late ? [backupSays(s, now)] : []),
    ...(s.certs.earliest !== undefined && (s.certs.state === 'warn' || s.certs.state === 'bad') ? [`certs ${until(s.certs.earliest, now)}`] : []),
  ];
}

/** One line where there are many. */
function Line({ s, to, now, old }: One): ReactNode {
  const version = major(s.image);
  const bad = wrong(s, now);
  const calm = [s.namespace, `${String(s.ready)}/${String(s.expected)}`, ...(version === undefined ? [] : [`PG ${version}`]), ...(bad.includes(backupSays(s, now)) ? [] : [backupSays(s, now)])];
  const about = [...bad, ...calm].join(' · ');
  const level = clusterLevel(s);
  return (
    <Link to={to} title={[s.name, about, clusterSays(s)].join('\n')} className={`flex min-h-14 items-center gap-2 rounded-lg px-2 py-1 hover:bg-panel ${focusRing}`}>
      <span className="flex w-14 shrink-0 justify-center">
        <ClusterScene s={s} unit={5} old={old} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5 text-sm font-medium">
          {level === 'ok' ? null : <Mark level={level} size={12} />}
          <span className="truncate">{s.name}</span>
          {s.health === 'healthy' ? null : <span className="shrink-0 text-xs font-normal text-muted">{HEALTH_LABEL[s.health]}</span>}
        </span>
        <span className={`block text-xs text-muted tabular-nums ${bad.length === 0 ? 'truncate' : 'wrap-anywhere'}`}>
          {bad.length === 0 ? null : (
            <span className="font-medium text-fg" data-wrong="">
              {bad.join(' · ')}
              {' · '}
            </span>
          )}
          {calm.join(' · ')}
        </span>
      </span>
    </Link>
  );
}

function Name({ s, large = false }: { s: Summary; large?: boolean }): ReactNode {
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span className={`max-w-full truncate font-semibold ${large ? 'text-2xl' : 'text-lg'}`} title={s.name}>
        {s.name}
      </span>
      <span className="max-w-full truncate text-xs text-muted">{s.namespace}</span>
      {s.health === 'healthy' ? null : <HealthPill s={s} />}
    </span>
  );
}

function Pills({ s, now }: { s: Summary; now: number }): ReactNode {
  return (
    <span className="flex flex-wrap gap-1">
      <BackupPill s={s} now={now} />
      <ArchivePill s={s} />
      <CertPill s={s} now={now} />
    </span>
  );
}

function Figures({ s }: { s: Summary }): ReactNode {
  const version = major(s.image);
  return (
    <span className="mt-auto flex min-w-0 flex-wrap items-baseline gap-x-4 gap-y-1 text-xs text-muted" data-figures="">
      <span>
        <span className="text-base font-semibold text-fg tabular-nums">
          {s.ready}/{s.expected}
        </span>{' '}
        ready
      </span>
      {s.primary === undefined ? null : (
        <span className="max-w-full truncate" title={s.primary}>
          primary {s.primary}
        </span>
      )}
      {version === undefined ? null : <span>PG {version}</span>}
    </span>
  );
}
