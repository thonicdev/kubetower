import { summaryOf, type ExtensionState, type Level, type ListPart } from '@kubetower/ui';

import { KafkaProblem, getOverview, type Overview, type Summary } from './data';
import { clusterLevel } from './figures';
import { HEALTH_LABEL } from './parts';
import { cutNote, noteOf } from './states';

/** The filters, as the head and the address name them. */
export const FILTERS = ['notReady', 'paused', 'unknown', 'ready', 'warnings'] as const;
export type Filter = '' | (typeof FILTERS)[number];

export function matches(s: Summary, f: Filter): boolean {
  return f === '' || (f === 'warnings' ? s.warnings.length > 0 : s.health === f);
}

/** What the head counts, each a filter. */
export function parts(o: Overview): ListPart[] {
  const part = (key: Exclude<Filter, ''>, level: Level, label: string): ListPart => ({ key, level, label, count: o.clusters.filter((s) => matches(s, key)).length });
  return [
    part('notReady', 'bad', HEALTH_LABEL.notReady),
    part('warnings', 'warn', 'With warnings'),
    part('unknown', 'unknown', HEALTH_LABEL.unknown),
    part('paused', 'off', HEALTH_LABEL.paused),
    part('ready', 'ok', HEALTH_LABEL.ready),
  ];
}

export const calm = (o: Overview): string | undefined => (o.clusters.every((s) => clusterLevel(s) === 'ok') ? 'ready' : undefined);

export async function home(cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  try {
    return stateOf(await getOverview(cluster, signal));
  } catch (error) {
    if (error instanceof KafkaProblem && error.code.startsWith('kind_')) return { level: 'off', text: 'Not installed' };
    throw error;
  }
}

/** What its page notes under the head, or on a cluster's tile. */
const unread = (o: Overview): string | undefined =>
  noteOf('Node pools', o.pools) !== undefined ? 'Node pools not read' : o.clusters.some((s) => cutNote(s) !== undefined) ? 'Partly read' : undefined;

export const stateOf = (o: Overview): ExtensionState =>
  summaryOf({ parts: parts(o), total: o.clusters.length, floor: !o.complete, noun: 'clusters', one: 'cluster', calm: calm(o), unread: unread(o) });
