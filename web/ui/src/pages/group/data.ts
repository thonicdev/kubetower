import { useQuery, type UseQueryResult } from '@tanstack/react-query';

import { asList, asValue, request, type ListResult, type ValueResult } from '../../api';
import type { ListEnvelopeWire, ValueEnvelopeWire } from '../../api/envelope';
import type { components, paths } from '../../api/schema';

type Schemas = components['schemas'];
export type GroupKind = Schemas['GroupKind'];
export type TroubleEntry = Schemas['TroubleEntry'];

/** A heading's page, each envelope narrowed: a refused kind has no figure. */
export interface GroupAnswer {
  readonly kinds: Readonly<Record<string, ValueResult<GroupKind>>>;
  readonly trouble: ListResult<TroubleEntry>;
  /** There may be more in trouble than the list holds. */
  readonly partial: boolean;
  readonly accessNote: string | undefined;
}

function kindsOf(wire: Schemas['GroupPage']['kinds']): Record<string, ValueResult<GroupKind>> {
  return Object.fromEntries(Object.entries(wire).map(([slug, kind]) => [slug, asValue(kind as ValueEnvelopeWire<GroupKind>)]));
}

const PATH = '/api/c/{cluster}/groups/{group}' satisfies keyof paths;

export async function getGroupPage(
  cluster: string,
  group: string,
  namespaces: readonly string[],
  signal?: AbortSignal,
): Promise<ValueResult<GroupAnswer>> {
  const at = PATH.replace('{cluster}', encodeURIComponent(cluster)).replace('{group}', encodeURIComponent(group));
  const query = new URLSearchParams(namespaces.map((one) => ['namespace', one])).toString();
  const wire = await request<ValueEnvelopeWire<Schemas['GroupPage']>>(query === '' ? at : `${at}?${query}`, signal ? { signal } : {});
  const page = asValue(wire);
  if (page.state !== 'ok') return page;
  return {
    ...page,
    data: {
      kinds: kindsOf(page.data.kinds),
      trouble: asList(page.data.trouble as ListEnvelopeWire<TroubleEntry>),
      partial: page.data.partial,
      accessNote: page.data.accessNote,
    },
  };
}

const FIGURES = '/api/c/{cluster}/figures' satisfies keyof paths;

/** The figures of kinds chosen one by one, as their headings' pages say them. */
export interface KindFigures {
  readonly kinds: Readonly<Record<string, ValueResult<GroupKind>>>;
  readonly accessNote: string | undefined;
}

export async function getKindFigures(
  cluster: string,
  slugs: readonly string[],
  namespaces: readonly string[],
  signal?: AbortSignal,
): Promise<ValueResult<KindFigures>> {
  const query = new URLSearchParams([...slugs.map((one) => ['kind', one]), ...namespaces.map((one) => ['namespace', one])]).toString();
  const wire = await request<ValueEnvelopeWire<Schemas['KindFigures']>>(
    `${FIGURES.replace('{cluster}', encodeURIComponent(cluster))}?${query}`,
    signal ? { signal } : {},
  );
  const read = asValue(wire);
  if (read.state !== 'ok') return read;
  return { ...read, data: { kinds: kindsOf(read.data.kinds), accessNote: read.data.accessNote } };
}

/** Read while the page is open. A kind marked or unmarked asks again, and the
 *  figures already read stay meanwhile. */
export function useKindFigures(
  cluster: string,
  slugs: readonly string[],
  namespaces: readonly string[],
): UseQueryResult<ValueResult<KindFigures>> {
  const where = [...namespaces].sort().join(',');
  return useQuery({
    queryKey: ['figures', cluster, where, [...slugs].sort()],
    queryFn: ({ signal }) => getKindFigures(cluster, slugs, namespaces, signal),
    enabled: slugs.length > 0,
    refetchInterval: 15_000,
    placeholderData: (held, query) => (query?.queryKey[1] === cluster && query.queryKey[2] === where ? held : undefined),
  });
}

/** Read while the page is open, as often as the cluster's page. */
export function useGroupPage(
  cluster: string,
  group: string,
  namespaces: readonly string[],
): UseQueryResult<ValueResult<GroupAnswer>> {
  return useQuery({
    queryKey: ['group', cluster, group, [...namespaces].sort()],
    queryFn: ({ signal }) => getGroupPage(cluster, group, namespaces, signal),
    refetchInterval: 15_000,
  });
}
