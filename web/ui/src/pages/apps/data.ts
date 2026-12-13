import { useMutation, useQuery, useQueryClient, type UseMutationResult, type UseQueryResult } from '@tanstack/react-query';

import {
  asList,
  asValue,
  queryKeys,
  request,
  type ActOutcome,
  type ConfirmationPlan,
  type ListResult,
  type ValueResult,
} from '../../api';
import type { ListEnvelopeWire, ValueEnvelopeWire } from '../../api/envelope';
import type { components } from '../../api/schema';
import { clusterPath } from '../../clusters/clusterPath';

/**
 * The applications on one cluster: `GET /api/c/{cluster}/apps`, the
 * namespace selection repeated as Helm's is (`pages/helm/data.ts` says why).
 */

type Schemas = components['schemas'];

export type AppSummary = Schemas['AppSummary'];
export type AppsSetting = Schemas['AppsSetting'];
export type AppPart = Schemas['AppPart'];
export type AppDetail = Schemas['AppDetail'];
export type AppComponent = Schemas['AppComponent'];
export type AppCheck = Schemas['AppCheck'];
export type AppCheckItem = Schemas['AppCheckItem'];
export type AppKey = Schemas['AppKey'];

export type Applications = ListResult<AppSummary> & {
  /** The kinds not read: their objects are missing from every application. */
  readonly unread?: AppPart[];
  /** The access review narrowed a list, in the server's sentence. */
  readonly accessNote?: string;
};

export async function getApplications(
  cluster: string,
  namespaces: readonly string[],
  signal?: AbortSignal,
): Promise<Applications> {
  const query = new URLSearchParams();
  for (const namespace of namespaces) query.append('namespace', namespace);
  const base = `/api/c/${encodeURIComponent(cluster)}/apps`;
  const wire = await request<ListEnvelopeWire<AppSummary> & { unread?: AppPart[]; accessNote?: string }>(
    namespaces.length === 0 ? base : `${base}?${query.toString()}`,
    signal ? { signal } : {},
  );
  return {
    ...asList(wire),
    ...(wire.unread === undefined || wire.unread.length === 0 ? {} : { unread: wire.unread }),
    ...(wire.accessNote === undefined || wire.accessNote === '' ? {} : { accessNote: wire.accessNote }),
  };
}

export const appsKey = (cluster: string, namespaces: readonly string[]) =>
  ['apps', cluster, [...namespaces].join(',')] as const;

/**
 * The Applications switch on one cluster (`GET /api/c/{cluster}/settings/apps`):
 * off until it is turned on. The one place the front end asks whether
 * Applications is on: the page and Settings both read it here.
 */
export const appsSwitchKey = (cluster: string) => ['apps-switch', cluster] as const;

function appsSwitchPath(cluster: string): string {
  return `/api/c/${encodeURIComponent(cluster)}/settings/apps`;
}

export function useAppsSwitch(cluster: string | undefined): UseQueryResult<AppsSetting> {
  return useQuery({
    queryKey: appsSwitchKey(cluster ?? ''),
    queryFn: ({ signal }) => request<AppsSetting>(appsSwitchPath(cluster ?? ''), { signal }),
    enabled: cluster !== undefined,
  });
}

/** Turns it on or off; the switch and the cluster's menu are read again. */
export function useSetAppsSwitch(cluster: string): UseMutationResult<AppsSetting, Error, boolean> {
  const cache = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) =>
      request<AppsSetting>(appsSwitchPath(cluster), { method: 'PUT', body: { enabled } }),
    onSuccess: (next) => {
      cache.setQueryData(appsSwitchKey(cluster), next);
    },
    onSettled: async () => {
      await Promise.all([
        cache.invalidateQueries({ queryKey: appsSwitchKey(cluster) }),
        cache.invalidateQueries({ queryKey: queryKeys.nav(cluster) }),
      ]);
    },
  });
}

/** Readiness moves under the reader, so the list is read again on the
 *  resource lists' pace. */
const REFRESH_MS = 10_000;

export function useApplications(
  cluster: string | undefined,
  namespaces: readonly string[],
): UseQueryResult<Applications> {
  return useQuery({
    queryKey: appsKey(cluster ?? '', namespaces),
    queryFn: ({ signal }) => getApplications(cluster ?? '', namespaces, signal),
    enabled: cluster !== undefined,
    refetchInterval: REFRESH_MS,
  });
}

/** The four filters: every application, or one state. Running is healthy
 *  or rolling out: an application whose health could not be read is under
 *  All alone. */
export type AppFilter = 'all' | 'running' | 'stopped' | 'degraded';

export const APP_FILTERS: readonly { key: AppFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'running', label: 'Running' },
  { key: 'stopped', label: 'Stopped' },
  { key: 'degraded', label: 'Degraded' },
];

export function inFilter(app: AppSummary, filter: AppFilter): boolean {
  switch (filter) {
    case 'all':
      return true;
    case 'stopped':
      return app.health === 'stopped';
    case 'degraded':
      return app.health === 'degraded';
    case 'running':
      return app.health === 'healthy' || app.health === 'progressing';
  }
}

export function parseFilter(value: string): AppFilter {
  return APP_FILTERS.some((one) => one.key === value) ? (value as AppFilter) : 'all';
}

/** The applications holding every word of `search`, case aside: a word
 *  `key=value` holds where that field is the value (`origin=helm`,
 *  `namespace=games`), as a list's box reads one. */
export function matching(apps: readonly AppSummary[], search: string): readonly AppSummary[] {
  const words = search
    .toLowerCase()
    .split(/\s+/)
    .filter((word) => word !== '');
  if (words.length === 0) return apps;
  return apps.filter((app) => {
    const fields: Record<string, string> = {
      name: app.name,
      origin: app.origin,
      namespace: app.namespaces.join(' '),
      health: app.health,
      entry: app.entry?.text ?? '',
    };
    const text = [...Object.values(fields), app.deployedBy ?? ''].join(' ').toLowerCase();
    return words.every((word) => {
      const [key, value] = word.split('=', 2);
      // Its own fields only: `constructor=x` names no field of it.
      if (value !== undefined && key !== undefined && Object.hasOwn(fields, key)) {
        return (fields[key] ?? '').toLowerCase().split(' ').includes(value);
      }
      return text.includes(word);
    });
  });
}

/* -------------------------------------------------------------------------- */
/* The page of one application                                                */
/* -------------------------------------------------------------------------- */

/**
 * Where one application's page is: `/c/:cluster/apps/:origin/:namespace/:name`.
 * The name is one segment, percent-encoded - a part-of value or an Argo CD
 * application's name may hold a `/` or a space - and the router hands it
 * back decoded. `namespaces` are where its objects are beyond the namespace
 * that scopes its name, read with it.
 */
export function appPath(cluster: string, key: AppKey, namespaces: readonly string[] = []): string {
  const base = `${clusterPath(cluster)}/apps/${encodeURIComponent(key.origin)}/${encodeURIComponent(
    key.namespace,
  )}/${encodeURIComponent(key.name)}`;
  const query = new URLSearchParams();
  for (const namespace of namespaces) if (namespace !== key.namespace) query.append('namespace', namespace);
  const search = query.toString();
  return search === '' ? base : `${base}?${search}`;
}

export async function getApplication(
  cluster: string,
  key: AppKey,
  namespaces: readonly string[],
  signal?: AbortSignal,
): Promise<ValueResult<AppDetail>> {
  const path = `/api${appPath(cluster, key, namespaces)}`;
  const wire = await request<ValueEnvelopeWire<AppDetail>>(path, signal ? { signal } : {});
  return asValue(wire);
}

export const appKey = (cluster: string, key: AppKey, namespaces: readonly string[]) =>
  ['app', cluster, key.origin, key.namespace, key.name, [...namespaces].join(',')] as const;

export function useApplication(
  cluster: string | undefined,
  key: AppKey | undefined,
  namespaces: readonly string[],
): UseQueryResult<ValueResult<AppDetail>> {
  const asked = key ?? { origin: 'namespace', namespace: '', name: '' };
  return useQuery({
    queryKey: appKey(cluster ?? '', asked, namespaces),
    queryFn: ({ signal }) => getApplication(cluster ?? '', asked, namespaces, signal),
    enabled: cluster !== undefined && key !== undefined,
    refetchInterval: REFRESH_MS,
  });
}

/** An origin the server knows, or nothing: an address naming another
 *  answers no application. */
export function originOf(value: string | undefined): AppKey['origin'] | undefined {
  const origins: readonly AppKey['origin'][] = ['part-of', 'instance', 'helm', 'argo', 'namespace'];
  return origins.find((one) => one === value);
}

/**
 * What one part of the health reads as.
 *
 * - The pods' part is the card's own reading (`health`): healthy, degraded,
 *   stopped, or unknown where a part was not read.
 * - Any other part: one item failing fails it; else a kind it is read from
 *   not read makes it unreadable, never ok; else one item on its way makes
 *   it progressing; else nothing at all is `none`, and the rest `ok`.
 *
 * A failure known beside a part not read stays a failure: an unknown never
 * hides a known fault.
 */
export type PartState = 'ok' | 'progressing' | 'failing' | 'stopped' | 'unreadable' | 'none';

export function partState(check: AppCheck): PartState {
  switch (check.health) {
    case 'healthy':
      return 'ok';
    case 'progressing':
      return 'progressing';
    case 'degraded':
      return 'failing';
    case 'stopped':
      return 'stopped';
    case 'unknown':
      return 'unreadable';
    case undefined:
      break;
  }
  if (check.items.some((item) => item.state === 'failing')) return 'failing';
  if ((check.unread ?? []).length > 0) return 'unreadable';
  if (check.items.some((item) => item.state === 'progressing')) return 'progressing';
  return check.items.length === 0 ? 'none' : 'ok';
}

/**
 * The application's health, aggregated over its parts: degraded where one
 * fails, stopped where its pods are, unknown where a part could not be read,
 * progressing where one is on its way, healthy otherwise. A rollout under way
 * is never a fault.
 */
export function pageHealth(checks: readonly AppCheck[]): AppSummary['health'] {
  const states = checks.map(partState);
  if (states.includes('failing')) return 'degraded';
  if (states.includes('stopped')) return 'stopped';
  if (states.includes('unreadable')) return 'unknown';
  if (states.includes('progressing')) return 'progressing';
  return 'healthy';
}

/** What a sum over some pods says: `2 of 3 pods measured`, or nothing where
 *  every pod was. */
export function usageTitle(app: AppSummary): string | undefined {
  if (app.measured === undefined || app.pods === undefined) return undefined;
  return `${String(app.measured)} of ${String(app.pods)} pods measured`;
}

/* -------------------------------------------------------------------------- */
/* Stop and Start                                                             */
/* -------------------------------------------------------------------------- */

export type AppAction = NonNullable<AppDetail['actions']>[number];
export type AppSwitch = AppAction['verb'];

function appActPath(cluster: string, key: AppKey, what: 'preview' | 'act'): string {
  return `/api${clusterPath(cluster)}/apps/${encodeURIComponent(key.origin)}/${encodeURIComponent(
    key.namespace,
  )}/${encodeURIComponent(key.name)}/${what}`;
}

/** What a Stop or a Start would write, object by object. Touches nothing. */
export function previewApp(
  cluster: string,
  key: AppKey,
  verb: AppSwitch,
  namespaces: readonly string[],
): Promise<ConfirmationPlan> {
  const more = namespaces.filter((namespace) => namespace !== key.namespace);
  return request<ConfirmationPlan>(appActPath(cluster, key, 'preview'), {
    method: 'POST',
    body: more.length === 0 ? { verb } : { verb, namespaces: more },
  });
}

/** Run the Stop or Start the plan was made for. A 409 carries the plan as
 *  it stands now. */
export function runApp(cluster: string, key: AppKey, token: string): Promise<ActOutcome> {
  return request<ActOutcome>(appActPath(cluster, key, 'act'), { method: 'POST', body: { token } });
}
