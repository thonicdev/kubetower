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
  const kinds: Record<string, ValueResult<GroupKind>> = {};
  for (const [slug, kind] of Object.entries(page.data.kinds)) kinds[slug] = asValue(kind as ValueEnvelopeWire<GroupKind>);
  return {
    ...page,
    data: {
      kinds,
      trouble: asList(page.data.trouble as ListEnvelopeWire<TroubleEntry>),
      partial: page.data.partial,
      accessNote: page.data.accessNote,
    },
  };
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
