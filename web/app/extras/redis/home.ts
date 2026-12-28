import { summaryOf, type ExtensionState, type ListPart } from '@kubetower/ui';

import { getInventory, type Deployment, type Health, type Inventory } from './data';

/** The filters, as the tiles and the address name them. */
export const FILTERS = ['all', 'degraded', 'down', 'unknown', 'redis', 'valkey'] as const;
export type Filter = (typeof FILTERS)[number];

export const WORD: Readonly<Record<Health, string>> = { healthy: 'Healthy', degraded: 'Degraded', down: 'Down', unknown: 'Not read' };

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

/** What the head counts, each a filter. */
export function parts(all: readonly Deployment[]): ListPart[] {
  const part = (key: Filter, label: string): ListPart => ({ key, label, count: all.filter((d) => matches(d, key)).length });
  return [
    { ...part('down', WORD.down), level: 'bad' },
    { ...part('degraded', WORD.degraded), level: 'warn' },
    { ...part('unknown', WORD.unknown), level: 'unknown' },
    part('redis', 'Redis'),
    part('valkey', 'Valkey'),
  ];
}

export const calm = (all: readonly Deployment[]): string | undefined => (all.every((d) => d.health === 'healthy') ? 'healthy' : undefined);

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getInventory(cluster, '', signal));

export function stateOf(data: Inventory): ExtensionState {
  const all = data.namespaces.flatMap((ns) => ns.deployments);
  return summaryOf({ parts: parts(all), total: all.length, floor: !data.complete, noun: 'deployments', one: 'deployment', calm: calm(all), unread: (data.podsNotes ?? []).length > 0 || (data.slicesNote ?? '') !== '' ? 'Partly read' : undefined });
}
