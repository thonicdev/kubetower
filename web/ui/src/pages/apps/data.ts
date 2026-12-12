import { useQuery, type UseQueryResult } from '@tanstack/react-query';

import { asList, request, type ListResult } from '../../api';
import type { ListEnvelopeWire } from '../../api/envelope';
import type { components } from '../../api/schema';

/**
 * The applications on one cluster: `GET /api/c/{cluster}/apps`, the
 * namespace selection repeated as Helm's is (`pages/helm/data.ts` says why).
 */

type Schemas = components['schemas'];

export type AppSummary = Schemas['AppSummary'];
export type AppPart = Schemas['AppPart'];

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

/** The four filters: every application, or one state. Running is healthy:
 *  an application whose health could not be read is under All alone. */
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
      return app.health === 'healthy';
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
