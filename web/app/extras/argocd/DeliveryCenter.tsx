import { useQuery } from '@tanstack/react-query';
import { type ReactNode } from 'react';
import { useParams, useSearchParams } from 'react-router';
import {
  Breakable,
  DataGrid,
  Failure,
  ListHead,
  ListView,
  StateNotice,
  TILES,
  TowerTile,
  focusRing,
  formatClock,
  formatInstant,
  useDeclarePageFacts,
  useMedia,
  Windowed,
  type GridColumn,
  type Level,
  type ListPart,
  type TileFact,
  type TileTone,
  type Trouble,
  btnSecondary,
  btnToggle,
} from '@kubetower/ui';

import type { Destination } from './application';
import { APPLICATION_KIND, deliveryQuery, type Application, type Delivery, type Refusal } from './data';
import { ExternalArrow, ExternalLink } from './ExternalLink';
import { GitToCluster, LINE, healthLevel, joinedOf } from './figures';
import { ProjectsAndSets } from './ProjectsAndSets';
import { fluxQuery, type Flux, type FluxObject } from './flux';
import { GrantRead, Install, type EngineKey } from './NextSteps';
import { reportQuery } from './report';
import { argoLink, DEFAULT_SETTINGS, fluxLink, settingsQuery } from './settings';
import { ago, sourceLine, shortRevision } from './summary';
import {
  HEALTH_TONE,
  NOT_REPORTED,
  READY,
  SYNC_TONE,
  TEXT,
  Word,
  severity,
  spoken,
  tileToneOf,
  toneOf,
  worst,
  type Tone,
} from './words';

/**
 * The Delivery Center, at `/c/:cluster/x/argocd`: the Argo CD Applications and
 * the Flux CD Kustomizations and HelmReleases of one cluster, in two sections
 * that never answer for each other. An
 * Application's name opens its own page (`ApplicationPage.tsx`).
 *
 * ## What is not well, first
 *
 * The head counts the Applications and what is off about them, each count a
 * filter (`?status=`). Under it a search box (`?q=`) over name, namespace,
 * project, destination and source, for both engines, and the projects
 * (`?project=`). Then one tile per Application, worst first: Git and the
 * cluster joined or apart, what is wrong in words with the sentence that says
 * why, and the last sync, the revision and the source. A tile opens its
 * Application's page, where the drift is.
 *
 * Under them, the AppProjects and the failing ApplicationSets, from the report
 * route, read with the page.
 *
 * ## Every other answer drawn as itself
 *
 * - `complete: false` - the rows **and** a notice that they are not all of
 *   them (`extension.Page`);
 * - not installed, not served, ambiguous, refused - four refusals, four
 *   drawings (`data.ts`), the first and the last with what to do
 *   (`NextSteps.tsx`);
 * - a cluster the console does not know - one notice for the page, the
 *   console's sentence once and no retry, in place of both engines' sections:
 *   an answer about the address, not about Argo CD or Flux CD;
 * - a request that failed - the console's `Failure`, never a state.
 *
 * All of it goes through `ListView`, the only way a list reaches the screen in
 * this console.
 */
export function DeliveryCenter(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  // The tool and the UI addresses. A read that fails or is not back yet is the
  // default (auto, no links), never a reason to hold the page.
  // Until the answer is in the tool is auto; a tool the setting leaves out is
  // not asked again after it.
  const settingsRead = useQuery(settingsQuery(cluster));
  const settings = settingsRead.data ?? DEFAULT_SETTINGS;
  const wantArgo = settings.tool !== 'flux';
  const wantFlux = settings.tool !== 'argocd';
  const options = deliveryQuery(cluster);
  // Two observers of one query: the whole answer, for the notices around the
  // list, and the list alone, for `ListView`. One request between them.
  const delivery = useQuery({ ...options, enabled: wantArgo });
  const list = useQuery({ ...options, select: listOf, enabled: wantArgo });

  const incomplete = delivery.data?.incomplete;
  const refusal = delivery.data?.refusal;

  const fluxOptions = fluxQuery(cluster);
  const flux = useQuery({ ...fluxOptions, enabled: wantFlux });
  const fluxList = useQuery({ ...fluxOptions, select: fluxListOf, enabled: wantFlux });

  // **One engine present, the other not mentioned**:
  // an absent engine's section is left out entirely while the other one is
  // there, and says nothing. With neither present, both installs are offered.
  // Refused, not served, ambiguous or failed is not absent and is always
  // drawn. The Tool setting narrows this: one tool alone is the only section,
  // and `both` draws both whatever is installed.
  const argoAbsent = refusal === 'kind_unknown';
  const fluxAbsent = flux.data?.refusal === 'kind_unknown';
  const argoPresent = delivery.data !== undefined && !argoAbsent;
  const fluxPresent = flux.data !== undefined && !fluxAbsent;
  // Neither found, with both asked for: one short state, no install hints.
  const neither = settings.tool === 'auto' && argoAbsent && fluxAbsent;
  const showArgo = !neither && settings.tool !== 'flux' && (settings.tool === 'both' || !(argoAbsent && fluxPresent));
  const showFlux = !neither && settings.tool !== 'argocd' && (settings.tool === 'both' || !(fluxAbsent && argoPresent));

  // **No such cluster is one answer for the whole page**. Both routes
  // resolve the name the same way, so whichever says it first speaks for both,
  // and the page draws it once rather than once per engine.
  const unknown =
    refusal === 'cluster_unknown' ? delivery.data?.list : flux.data?.refusal === 'cluster_unknown' ? flux.data.list : undefined;

  // The filter lives in the address, so a narrowed page can be reloaded and
  // sent.
  const [params, setParams] = useSearchParams();
  const filter = parseFilter(params.get(FILTER_PARAMETER));
  const project = params.get(PROJECT_PARAMETER) ?? undefined;
  const search = params.get(SEARCH_PARAMETER) ?? '';
  const pick = (next: StatusFilter | undefined) =>
    setParams((p) => {
      const out = new URLSearchParams(p);
      if (next === undefined || (filter !== undefined && filterValue(filter) === filterValue(next))) out.delete(FILTER_PARAMETER);
      else out.set(FILTER_PARAMETER, filterValue(next));
      return out;
    });
  // The head says which filter it wants, and none for its total.
  const choose = (key: string) =>
    setParams((p) => {
      const out = new URLSearchParams(p);
      if (key === '') out.delete(FILTER_PARAMETER);
      else out.set(FILTER_PARAMETER, key);
      return out;
    });
  const pickProject = (next: string | undefined) =>
    setParams((p) => {
      const out = new URLSearchParams(p);
      if (next === undefined || next === project) out.delete(PROJECT_PARAMETER);
      else out.set(PROJECT_PARAMETER, next);
      return out;
    });
  // Status and project in one navigation: two calls in one click would each
  // start from this render's address, and the second would undo the first.
  const clearFilters = () =>
    setParams((p) => {
      const out = new URLSearchParams(p);
      out.delete(FILTER_PARAMETER);
      out.delete(PROJECT_PARAMETER);
      return out;
    });
  // Typing replaces the entry rather than pushing one per key.
  const type = (next: string) =>
    setParams(
      (p) => {
        const out = new URLSearchParams(p);
        if (next === '') out.delete(SEARCH_PARAMETER);
        else out.set(SEARCH_PARAMETER, next);
        return out;
      },
      { replace: true },
    );

  // The AppProjects and ApplicationSets, read with the page since they are
  // drawn on it.
  const report = useQuery({ ...reportQuery(cluster), enabled: delivery.data !== undefined && refusal === undefined });
  const fluxRows = flux.data?.list.state === 'ok' ? flux.data.list.items : [];
  const argoApps = delivery.data?.list.state === 'ok' ? delivery.data.list.items : undefined;
  useDeclarePageFacts({ title: 'Delivery Center' });

  // A count is what pressing it would show: what the project and the search leave.
  const counted = argoApps?.filter((row) => projectMatches(row, project) && searchMatches(row, search));
  const argoFilter = filter?.engine === 'argo' ? filter : undefined;

  const fetching = delivery.isFetching || flux.isFetching || report.isFetching;

  return (
    <div className="flex flex-col gap-4 p-4">
      {/* On a phone the counts have the width, under the name and the button. */}
      <div className="relative flex items-start gap-x-3">
        <div className="flex min-w-0 flex-1 flex-col max-sm:[&_h1]:pr-22">
          {counted === undefined ? (
            <h1 className="text-xl font-medium">Delivery Center</h1>
          ) : (
            <ListHead
              title="Delivery Center"
              noun="applications"
              one="application"
              total={counted.length}
              floor={incomplete !== undefined}
              calm={counted.every(isWell) ? 'synced and healthy' : undefined}
              parts={headParts(counted, argoFilter)}
              picked={argoFilter === undefined ? '' : filterValue(argoFilter)}
              onPick={choose}
            />
          )}
          <Summary apps={argoApps} at={delivery.dataUpdatedAt} />
        </div>
        <button
          type="button"
          onClick={() => {
            void delivery.refetch();
            void flux.refetch();
            if (delivery.data !== undefined && refusal === undefined) void report.refetch();
          }}
          disabled={fetching}
          className={`${btnSecondary} max-sm:absolute max-sm:top-0 max-sm:right-0`}
        >
          <svg aria-hidden="true" viewBox="0 0 16 16" className={`h-3.5 w-3.5 ${fetching ? 'animate-spin' : ''}`} fill="none" stroke="currentColor" strokeWidth="1.5">
            <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
          {fetching ? 'Reading…' : 'Refresh'}
        </button>
      </div>

      {unknown !== undefined && unknown.state !== 'ok' && unknown.state !== 'empty' ? (
        <div data-refusal="cluster_unknown">
          <StateNotice state={unknown.state} reason={unknown.reason} title="No such cluster" />
        </div>
      ) : (
        <>
          {neither ? null : <SearchBox value={search} onChange={type} />}

          {showArgo ? (
            <section aria-labelledby="engine-argocd" className="flex flex-col gap-3">
              <h2 id="engine-argocd" className={showFlux ? 'text-sm font-medium' : 'sr-only'}>
                Argo CD
              </h2>
              {incomplete === undefined ? null : <Incomplete note={incomplete} />}
              <ListView query={list} what="the Argo CD Applications">
                {(items) => (
                  <ArgoBoard
                    cluster={cluster}
                    apps={items}
                    filter={argoFilter}
                    project={project}
                    search={search}
                    hidden={filter?.engine === 'flux'}
                    argoUrl={settings.argoUrl}
                    onProject={pickProject}
                    onClear={clearFilters}
                  />
                )}
              </ListView>
              {refusal === undefined ? null : <NextStep refusal={refusal} subject={delivery.data?.subject} />}
              {delivery.data === undefined || refusal !== undefined ? null : report.isPending ? null : report.isError ? (
                <Failure error={report.error} onRetry={() => void report.refetch()} />
              ) : report.data.view === undefined ? (
                <p className="text-xs text-muted">{report.data.message}</p>
              ) : (
                <ProjectsAndSets cluster={cluster} view={report.data.view} active={project} onProject={pickProject} />
              )}
            </section>
          ) : null}

          {showFlux ? (
            <section aria-labelledby="engine-flux" className="flex flex-col gap-3">
              <h2 id="engine-flux" className="text-sm font-medium">
                Flux CD
              </h2>
              {fluxRows.length === 0 ? null : <FluxOverview flux={fluxRows} active={filter} onPick={pick} />}
              {flux.data?.note === undefined ? null : <p className="text-xs text-muted">{flux.data.note}</p>}

              <ListView query={fluxList} what="the Flux CD Kustomizations and HelmReleases">
                {(items) => (
                  <FluxObjects
                    rows={
                      filter?.engine === 'argo'
                        ? []
                        : items.filter((row) => fluxMatches(row, filter) && fluxSearched(row, search))
                    }
                    picked={filter !== undefined}
                    onClear={() => pick(undefined)}
                    uiUrl={settings.fluxUrl}
                  />
                )}
              </ListView>

              {flux.data?.refusal === undefined ? null : (
                <NextStep refusal={flux.data.refusal} subject={flux.data.subject} engine="flux" />
              )}
            </section>
          ) : null}

          {neither ? (
            <p data-neither="" className="rounded-lg border border-line bg-panel px-3 py-2.5 text-sm text-muted">
              No Argo CD or Flux on this cluster.
            </p>
          ) : null}
        </>
      )}
    </div>
  );
}

function fluxListOf(flux: Flux): Flux['list'] {
  return flux.list;
}

function listOf(delivery: Delivery): Delivery['list'] {
  return delivery.list;
}

/**
 * The list is not all of it. Drawn above the counts, so it is read before
 * they are.
 */
function Incomplete({ note }: { note: string }): ReactNode {
  return (
    <div role="status" data-complete="false" className="rounded-lg border border-line bg-panel-2 p-3 text-sm">
      <p className="font-medium text-warn">Incomplete list</p>
      <p className="mt-1 text-muted">{note}</p>
    </div>
  );
}

/**
 * What to do about each refusal. The state and the sentence above it say what
 * the cluster answered; this says which question to ask next, and it keeps
 * *not served* and *ambiguous* - which share a state - from reading as one.
 */
const NEXT: Readonly<Record<'kind_not_served' | 'kind_ambiguous', ReactNode>> = {
  kind_not_served: (
    <>
      The definition is there with every version set to <Code>served: false</Code>, which an interrupted Argo CD
      upgrade or removal leaves behind. <Code>kubectl get crd {APPLICATION_KIND} -o yaml</Code> shows it.
    </>
  ),
  kind_ambiguous: (
    <>
      This page does not choose between two definitions. <Code>kubectl api-resources | grep applications</Code>{' '}
      names both; nothing can be listed here until one of them is gone.
    </>
  ),
};

function NextStep({
  refusal,
  subject,
  engine = 'argocd',
}: {
  refusal: Refusal;
  subject: string | undefined;
  engine?: EngineKey;
}): ReactNode {
  // Argo CD's keeps the attribute it always had; Flux's is its own, so one
  // engine's next step is never read as the other's.
  const marker = engine === 'argocd' ? { 'data-refusal': refusal } : { 'data-flux-refusal': refusal };
  switch (refusal) {
    case 'kind_unknown':
      return (
        <div {...marker}>
          <Install engine={engine} />
        </div>
      );
    case 'list_forbidden':
      return (
        <div {...marker}>
          <GrantRead subject={subject} engine={engine} />
        </div>
      );
    case 'cluster_unknown':
      // The page's own notice says it, once, in place of both engines.
      return null;
    default:
      return (
        <p {...marker} className="text-xs text-muted">
          {NEXT[refusal]}
        </p>
      );
  }
}

function Code({ children }: { children: ReactNode }): ReactNode {
  return <code className="rounded-sm bg-panel-2 px-1 font-mono">{children}</code>;
}

// --- Argo CD: the head and the tiles ---------------------------------------

/**
 * The sync words, in the order they are read: what needs a look first, then
 * what cannot be told, then what is fine. A word Argo CD adds later lands
 * between the last two, drawn in its own spelling.
 */
const SYNC_ORDER: readonly string[] = ['OutOfSync', 'Unknown', NOT_REPORTED];

/** A word in plain words. `Unknown` and `not reported` say what they are
 *  about, because the sync and the health both have them. */
const SYNC_LABEL: Readonly<Record<string, string>> = {
  OutOfSync: 'Out of sync',
  Synced: 'Synced',
  Unknown: 'Sync unknown',
  [NOT_REPORTED]: 'Sync not reported',
};

const HEALTH_LABEL: Readonly<Record<string, string>> = {
  Unknown: 'Health unknown',
  [NOT_REPORTED]: 'Health not reported',
};

const syncWord = (app: Application) => (app.sync === '' ? NOT_REPORTED : app.sync);
const healthWord = (app: Application) => (app.health === '' ? NOT_REPORTED : app.health);

function syncRank(word: string): number {
  if (word === 'Synced') return SYNC_ORDER.length + 1;
  const at = SYNC_ORDER.indexOf(word);
  return at === -1 ? SYNC_ORDER.length : at;
}

function grouped<T>(rows: readonly T[], key: (row: T) => string): [string, T[]][] {
  const groups = new Map<string, T[]>();
  for (const row of rows) {
    const k = key(row);
    groups.set(k, [...(groups.get(k) ?? []), row]);
  }
  return [...groups.entries()];
}

/** The tile's tone: the worst of its health, its sync, a deletion and an error
 *  condition. */
export function appTone(app: Application): TileTone {
  const tones: TileTone[] = [tileToneOf(app.health, HEALTH_TONE), tileToneOf(app.sync, SYNC_TONE)];
  if (app.deleting) tones.push('warn');
  if (app.condition !== undefined) tones.push('bad');
  return worst(tones);
}

/** Worst first, then by sync word, then by name: out of sync and degraded
 *  before healthy. */
export function byWorst(a: Application, b: Application): number {
  return (
    severity(appTone(b)) - severity(appTone(a)) ||
    syncRank(syncWord(a)) - syncRank(syncWord(b)) ||
    a.name.localeCompare(b.name) ||
    a.namespace.localeCompare(b.namespace)
  );
}

const syncLabel = (word: string) => SYNC_LABEL[word] ?? spoken(word);
const healthLabel = (word: string) => HEALTH_LABEL[word] ?? spoken(word);
const syncLevel = (sync: string): Level => LINE[joinedOf(sync)];

/** Synced and Healthy and staying. In progress or unknown needs nobody and is not that. */
const isWell = (app: Application) => app.sync === 'Synced' && app.health === 'Healthy' && !app.deleting && app.condition === undefined;

/** Every word present, each a filter. The head draws those that are not fine, and the one picked at any count. */
export function headParts(apps: readonly Application[], picked: StatusFilter | undefined): ListPart[] {
  const words = (field: string, of: (app: Application) => string, level: (word: string) => Level, label: (word: string) => string) => {
    const counts = new Map(grouped(apps, of).map(([word, rows]) => [word, rows.length]));
    if (picked?.field === field && !counts.has(picked.value)) counts.set(picked.value, 0);
    return [...counts].map(([word, count]) => ({
      key: filterValue({ engine: 'argo', field, value: word }),
      level: level(word === NOT_REPORTED ? '' : word),
      label: label(word),
      count,
    }));
  };
  return [
    ...words('health', healthWord, healthLevel, healthLabel),
    ...words('sync', syncWord, syncLevel, syncLabel),
    { key: filterValue({ engine: 'argo', field: 'deleting', value: 'Deleting' }), level: 'warn', label: 'Deleting', count: apps.filter((a) => a.deleting).length },
  ];
}

/** How Argo CD names the cluster it runs in. */
const IN_CLUSTER_SERVER = 'https://kubernetes.default.svc';

/** The destination's cluster, or nothing when it is the one Argo CD runs in. */
function remoteOf(d: Destination): string | undefined {
  const name = d.name ?? '';
  const server = d.server ?? '';
  if (name === 'in-cluster') return undefined;
  if (name !== '') return name;
  if (server === '' || server === IN_CLUSTER_SERVER) return undefined;
  return server.replace(/^https?:\/\//, '').replace(/\/$/, '');
}

/**
 * The tile's one line: the project and where Argo CD applies it - the
 * namespace, behind its cluster when that is not the one Argo CD runs in.
 */
export function placeOf(app: Application): string | undefined {
  const d = app.destination ?? {};
  const remote = remoteOf(d);
  const ns = d.namespace === undefined || d.namespace === '' ? undefined : d.namespace;
  const where = remote !== undefined && ns !== undefined ? `${remote}/${ns}` : (remote ?? ns);
  const parts = [app.project, where].filter((p): p is string => p !== undefined && p !== '');
  return parts.length === 0 ? undefined : parts.join(' · ');
}

function ArgoBoard({
  cluster,
  apps,
  filter,
  project,
  search,
  hidden,
  argoUrl,
  onProject,
  onClear,
}: {
  cluster: string;
  apps: readonly Application[];
  filter: StatusFilter | undefined;
  project: string | undefined;
  search: string;
  /** A Flux status is picked: no Application matches it. */
  hidden: boolean;
  /** Argo CD's own UI, where one is set. */
  argoUrl: string | undefined;
  onProject: (p: string | undefined) => void;
  /** Lets go of the status and the project at once. */
  onClear: () => void;
}): ReactNode {
  const searched = apps.filter((row) => searchMatches(row, search) && argoMatches(row, filter));
  const shown = hidden ? [] : searched.filter((row) => projectMatches(row, project)).sort(byWorst);
  return (
    <div className="flex flex-col gap-4">
      <ProjectFilter apps={searched} active={project} onProject={onProject} />
      {shown.length === 0 ? (
        <Filtered picked={filter !== undefined || hidden || project !== undefined} onClear={onClear} />
      ) : (
        <ul aria-label="Applications" className={TILES}>
          <Windowed items={shown} more={(button) => <li className="col-span-full text-center">{button}</li>}>
            {(page) => page.map((app) => <AppTile key={`${app.namespace}/${app.name}`} cluster={cluster} app={app} argoUrl={argoUrl} />)}
          </Windowed>
        </ul>
      )}
    </div>
  );
}

const NO_PROJECT = '(no project)';
const projectOf = (app: Application) => (app.project === undefined || app.project === '' ? NO_PROJECT : app.project);

/** The projects present, each a filter, most Applications first. Drawn only
 *  where there is more than one, or one is picked. */
function ProjectFilter({
  apps,
  active,
  onProject,
}: {
  apps: readonly Application[];
  active: string | undefined;
  onProject: (p: string | undefined) => void;
}): ReactNode {
  const counts = new Map<string, number>();
  for (const [name, rows] of grouped(apps, projectOf)) counts.set(name, rows.length);
  if (active !== undefined && !counts.has(active)) counts.set(active, 0);
  if (counts.size < 2 && active === undefined) return null;
  const rows = [...counts.entries()].sort(([a, n], [b, m]) => m - n || a.localeCompare(b));
  return (
    <div data-project-filters="">
      <ChipRow title="Project" label="Applications by project">
        {rows.map(([name, n]) => (
          <Chip
            key={name}
            data-project-filter={name}
            count={n}
            label={name}
            pressed={active === name}
            onClick={() => onProject(name)}
          />
        ))}
      </ChipRow>
    </div>
  );
}

/** One row of filter chips under its name. */
function ChipRow({ title, label, children }: { title: string; label: string; children: ReactNode }): ReactNode {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <span className="w-14 shrink-0 text-2xs font-medium tracking-eyebrow text-muted uppercase">{title}</span>
      <ul aria-label={label} className="flex flex-wrap gap-1.5">
        {children}
      </ul>
    </div>
  );
}

/** A filter, as a chip: the word and the count. A pressed chip is the accent's. */
function Chip({
  label,
  count,
  pressed,
  onClick,
  ...data
}: {
  label: string;
  count: number;
  pressed: boolean;
  onClick: () => void;
} & { readonly [key: `data-${string}`]: string | undefined }): ReactNode {
  return (
    <li {...data}>
      <button
        type="button"
        aria-pressed={pressed}
        onClick={onClick}
        className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs transition-colors ${
          pressed ? 'border-accent bg-accent/15 text-fg' : 'border-line bg-panel-2 text-fg hover:border-muted'
        } ${focusRing}`}
      >
        <span aria-hidden="true" className={`h-2 w-2 rounded-full ${count === 0 ? 'bg-line' : 'bg-accent'}`} />
        {label} <span className={`tabular-nums ${count === 0 ? 'text-muted' : 'font-medium'}`}>{count}</span>
      </button>
    </li>
  );
}

/** What a sync that did not succeed answered. */
function failureOf(app: Application): string | undefined {
  const last = app.lastSync;
  if (last === undefined || (last.phase !== 'Failed' && last.phase !== 'Error')) return undefined;
  return last.message === undefined || last.message === '' ? undefined : `sync ${last.phase.toLowerCase()}: ${last.message}`;
}

/**
 * What is off about an Application, each in a word, with Argo CD's own
 * sentence about it: an error condition's, a failed sync's, the health's, or
 * how many resources differ. Of one that is synced and healthy, nothing.
 */
export function troublesOf(app: Application): Trouble[] {
  const health = healthLevel(app.health);
  const failure = failureOf(app);
  const n = app.outOfSyncCount ?? 0;
  const differ = n === 0 ? undefined : `${String(n)} ${n === 1 ? 'resource differs' : 'resources differ'} from git`;
  return [
    ...(app.condition === undefined ? [] : [{ level: 'bad' as const, word: spoken(app.condition.type), more: app.condition.message }]),
    ...(health === 'ok' ? [] : [{ level: health, word: healthLabel(healthWord(app)), more: failure ?? app.healthMessage }]),
    ...(app.sync === 'Synced' ? [] : [{ level: syncLevel(app.sync), word: syncLabel(syncWord(app)), more: failure ?? differ }]),
    ...(app.deleting ? [{ level: 'warn' as const, word: 'Deleting' }] : []),
  ];
}

/** The last sync, in a few words: what it did and how long ago. */
function lastSyncFact(app: Application): TileFact {
  const last = app.lastSync;
  if (last === undefined) return { key: 'sync', text: 'no sync recorded' };
  const at = last.finishedAt ?? last.startedAt;
  const when = at === undefined ? '' : ` ${ago(at)}`;
  return {
    key: 'sync',
    text: last.phase === 'Succeeded' ? `synced${when}` : last.phase === 'Running' ? 'syncing…' : `sync ${last.phase.toLowerCase()}${when}`,
    title: at === undefined ? last.phase : `${last.phase}, ${formatInstant(at, { seconds: true })}`,
    strong: last.phase !== 'Succeeded',
  };
}

/** One Application. The whole tile opens its page, where the drift is. */
function AppTile({ cluster, app, argoUrl }: { cluster: string; app: Application; argoUrl: string | undefined }): ReactNode {
  const source = sourceLine(app);
  const troubles = troublesOf(app);
  const facts: TileFact[] = [
    lastSyncFact(app),
    ...(app.revision === undefined || app.revision === '' ? [] : [{ key: 'revision', text: shortRevision(app.revision), title: app.revision }]),
    ...(app.automatedSync === true ? [{ key: 'auto', text: 'auto-sync', title: 'The sync policy is automated: Argo CD syncs it on its own.' }] : []),
    ...(source === undefined ? [] : [{ key: 'source', text: source.text, title: source.title }]),
  ];
  return (
    <li className="min-w-0" data-app={`${app.namespace}/${app.name}`}>
      <TowerTile
        to={applicationPath(cluster, app.namespace, app.name)}
        name={app.name}
        sub={placeOf(app) ?? ''}
        title={[`${app.namespace}/${app.name}`, ...troubles.map((t) => (t.more === undefined ? t.word : `${t.word}: ${t.more}`))].join('\n')}
        troubles={troubles}
        drawing={<GitToCluster joined={joinedOf(app.sync)} health={healthLevel(app.health)} />}
        facts={facts}
        corner={argoUrl === undefined ? undefined : <ExternalArrow href={argoLink(argoUrl, app.namespace, app.name)} label={`Open ${app.name} in Argo CD`} />}
      />
    </li>
  );
}

export function applicationPath(cluster: string, namespace: string, name: string): string {
  return `/c/${encodeURIComponent(cluster)}/x/argocd/applications/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`;
}

// --- Flux CD -------------------------------------------------------------------

function Ready({ row }: { row: FluxObject }): ReactNode {
  return (
    <span className="flex flex-wrap gap-1">
      {row.deleting ? (
        <span data-deleting="true" title="metadata.deletionTimestamp is set.">
          <Word word="Deleting" grades={{ Deleting: 'warn' }} />
        </span>
      ) : null}
      {row.suspended ? (
        <span data-suspended="true" title="spec.suspend is true: Flux will not reconcile this until it is resumed.">
          <Word word="Suspended" grades={{ Suspended: 'warn' }} />
        </span>
      ) : null}
      {row.stalled ? (
        <span data-stalled="true" title="Flux's Stalled condition: it stopped trying until something changes.">
          <Word word="Stalled" grades={{ Stalled: 'bad' }} />
        </span>
      ) : null}
      <Word word={row.ready} grades={READY} />
    </span>
  );
}

const readyWords = (row: FluxObject): string => `${row.deleting ? 'Deleting  ' : ''}${row.suspended ? 'Suspended  ' : ''}${row.stalled ? 'Stalled  ' : ''}${row.ready || NOT_REPORTED}`;

const FLUX_COLUMNS: readonly GridColumn<FluxObject>[] = [
  {
    key: 'kind',
    label: 'Kind',
    measure: (row) => row.kind,
    cell: (row) => <span className="text-muted">{row.kind}</span>,
  },
  {
    key: 'namespace',
    label: 'Namespace',
    measure: (row) => row.namespace,
    cell: (row) => <span className="text-muted">{row.namespace}</span>,
  },
  { key: 'name', label: 'Name', wrap: 'wrap', measure: (row) => row.name, cell: (row) => row.name },
  {
    key: 'ready',
    label: 'Ready',
    measure: readyWords,
    cell: (row) => <Ready row={row} />,
  },
  {
    key: 'reason',
    label: 'Reason',
    wrap: 'wrap',
    measure: (row) => `${row.reason ?? ''}${row.reconciling ? ' · reconciling' : ''}`,
    cell: (row) => (
      <span title={row.message} className="text-muted">
        {row.reason}
        {row.reconciling ? ' · reconciling' : ''}
      </span>
    ),
  },
  {
    key: 'revision',
    label: 'Revision',
    wrap: 'wrap',
    measure: (row) => row.revision ?? '',
    cell: (row) => <span className="font-mono text-xs text-muted">{row.revision}</span>,
  },
];

/** What a narrow table says under the name of an object. */
function FluxIdentity({ row }: { row: FluxObject }): ReactNode {
  return (
    <>
      <span className="block text-2xs text-muted">{row.namespace}</span>
      <span className="block text-2xs text-muted">{row.kind}</span>
      {row.revision === undefined ? null : (
        <span className="block font-mono text-2xs text-muted">
          <Breakable text={row.revision} />
        </span>
      )}
    </>
  );
}

/** The state, with its reason under it. */
function FluxState({ row }: { row: FluxObject }): ReactNode {
  return (
    <>
      <Ready row={row} />
      <span title={row.message} className="block text-2xs wrap-anywhere text-muted">
        {row.reason}
        {row.reconciling ? ' · reconciling' : ''}
      </span>
    </>
  );
}

/** Where seven columns would break their words, two: the rest is under the name and under the state. */
const fluxNarrow = (uiUrl: string | undefined): readonly GridColumn<FluxObject>[] => [
  {
    key: 'name',
    label: 'Name',
    wrap: 'prose',
    measure: (row) => row.name,
    cell: (row) => (
      <span className="block wrap-anywhere" data-narrow="flux">
        {row.name}
        <FluxIdentity row={row} />
      </span>
    ),
  },
  {
    key: 'ready',
    label: 'Ready',
    wrap: 'prose',
    measure: (row) => row.reason ?? readyWords(row),
    cell: (row) => (
      <>
        <FluxState row={row} />
        {uiUrl === undefined ? null : <FluxLink uiUrl={uiUrl} row={row} />}
      </>
    ),
  },
];

/** On the narrowest phones, one: the state is under the name. */
const fluxSingle = (uiUrl: string | undefined): readonly GridColumn<FluxObject>[] => [
  {
    key: 'name',
    label: 'Name',
    wrap: 'prose',
    measure: (row) => row.name,
    cell: (row) => (
      <span className="block wrap-anywhere" data-narrow="flux">
        {row.name}
        <span className="block py-1">
          <FluxState row={row} />
        </span>
        <FluxIdentity row={row} />
        {uiUrl === undefined ? null : <FluxLink uiUrl={uiUrl} row={row} />}
      </span>
    ),
  },
];

function FluxLink({ uiUrl, row }: { uiUrl: string; row: FluxObject }): ReactNode {
  const href = fluxLink(uiUrl, row.kind, row.namespace, row.name);
  return href === undefined ? null : (
    <ExternalLink href={href} label={`Open ${row.name} in Flux`}>
      Open in Flux
    </ExternalLink>
  );
}

function FluxObjects({
  rows,
  picked,
  onClear,
  uiUrl,
}: {
  rows: readonly FluxObject[];
  picked: boolean;
  onClear: () => void;
  /** The Weave GitOps UI, where one is set. */
  uiUrl: string | undefined;
}): ReactNode {
  // The console's own menu takes a fifth of a window of 1280.
  const narrow = useMedia('(max-width: 1279px)');
  const single = useMedia('(max-width: 389px)');
  if (rows.length === 0) return <Filtered picked={picked} onClear={onClear} />;
  const wide: readonly GridColumn<FluxObject>[] =
    uiUrl === undefined ? FLUX_COLUMNS : [...FLUX_COLUMNS, { key: 'ui', label: 'UI', measure: () => 'Open in Flux', cell: (row) => <FluxLink uiUrl={uiUrl} row={row} /> }];
  const columns = single ? fluxSingle(uiUrl) : narrow ? fluxNarrow(uiUrl) : wide;
  return (
    <DataGrid
      columns={columns}
      rows={rows}
      rowKey={(row) => `${row.kind}/${row.namespace}/${row.name}`}
      label="Flux CD Kustomizations and HelmReleases on this cluster"
      empty={null}
    />
  );
}

/** Flux's statuses at a glance, each count a filter on the table below. */
function FluxOverview({
  flux,
  active,
  onPick,
}: {
  flux: readonly FluxObject[];
  active: StatusFilter | undefined;
  onPick: (f: StatusFilter | undefined) => void;
}): ReactNode {
  const suspended = flux.filter((o) => o.suspended).length;
  const stalled = flux.filter((o) => o.stalled).length;
  const order = Object.keys(READY);
  const ready = grouped(flux, (o) => (o.ready === '' ? NOT_REPORTED : o.ready))
    .map(([word, rows]) => [word, rows.length] as const)
    .sort(([a], [b]) => (order.indexOf(a) + 1 || 99) - (order.indexOf(b) + 1 || 99) || a.localeCompare(b));
  const chip = (f: StatusFilter, count: number, tone: Tone) => {
    const on = active !== undefined && filterValue(active) === filterValue(f);
    return (
      <button
        key={filterValue(f)}
        type="button"
        aria-pressed={on}
        data-filter={filterValue(f)}
        onClick={() => onPick(f)}
        className={btnToggle(on)}
      >
        <span className={TEXT[tone]}>{f.value}</span>
        <span className="tabular-nums text-fg">{count}</span>
      </button>
    );
  };
  return (
    <div data-overview="flux" role="group" aria-label="Flux CD by status" className="flex flex-wrap items-center gap-2">
      <span className="text-xs whitespace-nowrap text-muted">
        {flux.length} {flux.length === 1 ? 'object' : 'objects'}
      </span>
      {ready.map(([w, n]) => chip({ engine: 'flux', field: 'ready', value: w }, n, toneOf(w, READY)))}
      {suspended === 0 ? null : chip({ engine: 'flux', field: 'suspended', value: 'Suspended' }, suspended, 'warn')}
      {stalled === 0 ? null : chip({ engine: 'flux', field: 'stalled', value: 'Stalled' }, stalled, 'bad')}
      {active?.engine === 'flux' ? <ShowAll onClear={() => onPick(undefined)} /> : null}
    </div>
  );
}

// --- the filter -------------------------------------

export interface StatusFilter {
  engine: 'argo' | 'flux';
  /** `sync`, `health` or `deleting` for Argo CD; `ready`, `suspended` or
   *  `stalled` for Flux CD. */
  field: string;
  value: string;
}

export const FILTER_PARAMETER = 'status';
export const PROJECT_PARAMETER = 'project';
export const SEARCH_PARAMETER = 'q';

/** Every word of the search is found somewhere in the Application: its name,
 *  namespace, project, destination or source. Case does not matter. */
export function searchMatches(row: Application, search: string): boolean {
  const words = search.toLowerCase().split(/\s+/).filter((w) => w !== '');
  if (words.length === 0) return true;
  const d = row.destination ?? {};
  const src = row.source ?? {};
  const hay = [row.name, row.namespace, row.project, d.name, d.server, d.namespace, src.repoURL, src.path, src.chart, src.targetRevision]
    .filter((v): v is string => v !== undefined && v !== '')
    .join(' ')
    .toLowerCase();
  return words.every((w) => hay.includes(w));
}

export function projectMatches(row: Application, project: string | undefined): boolean {
  return project === undefined || projectOf(row) === project;
}

function fluxSearched(row: FluxObject, search: string): boolean {
  const words = search.toLowerCase().split(/\s+/).filter((w) => w !== '');
  const hay = `${row.kind} ${row.namespace} ${row.name} ${row.revision ?? ''}`.toLowerCase();
  return words.every((w) => hay.includes(w));
}

/** How many projects, and when the page was read. Nothing while it is not. */
function Summary({ apps, at }: { apps: readonly Application[] | undefined; at: number }): ReactNode {
  if (apps === undefined || at === 0) return null;
  const projects = new Set(apps.map(projectOf)).size;
  return (
    <p className="text-xs text-muted tabular-nums" data-argo-summary="">
      {projects} {projects === 1 ? 'project' : 'projects'} · read at {formatClock(new Date(at))}
    </p>
  );
}

/** The search, as Argo CD's own UI puts it: one box over every Application. */
function SearchBox({ value, onChange }: { value: string; onChange: (next: string) => void }): ReactNode {
  return (
    <div className="relative w-full max-w-xl">
      <svg
        aria-hidden="true"
        viewBox="0 0 16 16"
        className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
      >
        <circle cx="7" cy="7" r="4.5" />
        <path d="m10.5 10.5 3 3" strokeLinecap="round" />
      </svg>
      <input
        type="search"
        value={value}
        onChange={(event) => onChange(event.currentTarget.value)}
        placeholder="Search applications"
        title="Name, project, namespace or repository"
        aria-label="Search applications"
        data-argo-search=""
        className={`w-full rounded-lg border border-line bg-panel py-2 pr-3 pl-9 text-sm placeholder:text-muted ${focusRing}`}
      />
    </div>
  );
}

export function filterValue(f: StatusFilter): string {
  return `${f.engine}.${f.field}.${f.value}`;
}

export function parseFilter(raw: string | null): StatusFilter | undefined {
  if (raw === null) return undefined;
  const [engine, field, ...rest] = raw.split('.');
  if ((engine !== 'argo' && engine !== 'flux') || field === undefined || rest.length === 0) return undefined;
  return { engine, field, value: rest.join('.') };
}

const word = (w: string) => (w === '' ? NOT_REPORTED : w);

export function argoMatches(row: Application, f: StatusFilter | undefined): boolean {
  if (f?.engine !== 'argo') return true;
  if (f.field === 'sync') return word(row.sync) === f.value;
  if (f.field === 'health') return word(row.health) === f.value;
  if (f.field === 'deleting') return row.deleting;
  return true;
}

export function fluxMatches(row: FluxObject, f: StatusFilter | undefined): boolean {
  if (f?.engine !== 'flux') return true;
  if (f.field === 'ready') return word(row.ready) === f.value;
  if (f.field === 'suspended') return row.suspended;
  if (f.field === 'stalled') return row.stalled;
  return true;
}

/** Clears whatever status is picked: the way back from a filter, whichever
 *  chip set it and whether or not that chip is still drawn. */
function ShowAll({ onClear }: { onClear: () => void }): ReactNode {
  return (
    <button
      type="button"
      data-show-all=""
      onClick={onClear}
      className={`self-center ${btnSecondary}`}
    >
      Show all
    </button>
  );
}

/** A section the filters or the search narrowed to nothing, with the way
 *  back from the filters. The search box is its own way back. */
function Filtered({ picked, onClear }: { picked: boolean; onClear: () => void }): ReactNode {
  return (
    <p className="flex items-center gap-2 text-xs text-muted" data-filtered={picked ? 'filters' : 'search'}>
      {picked ? 'None here matches the filters picked.' : 'Nothing here matches the search.'}
      {picked ? <ShowAll onClear={onClear} /> : null}
    </p>
  );
}
