import { ApiError, summaryOf, type ExtensionState, type Level, type ListPart } from '@kubetower/ui';

import { getDelivery, type Application, type Refusal } from './data';
import { getFlux, type FluxObject } from './flux';
import { getReport, type ReportAnswer } from './report';
import { DEFAULT_SETTINGS, getSettings } from './settings';
import { HEALTH_TONE, spoken, tileToneOf } from './words';

/** One engine: what is wrong with each thing it applies, in words, and how much of it was read. */
interface Engine {
  absent: boolean;
  wrong: readonly { level: Level; word: string }[];
  total: number;
  floor: boolean;
}

/** The engines its page draws, by the same setting: one that is absent is not mentioned beside the other. */
export async function home(cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  const { tool } = await getSettings(cluster, signal).catch(() => DEFAULT_SETTINGS);
  const engines: Engine[] = [];
  if (tool !== 'flux') {
    const { list, incomplete, refusal } = await getDelivery(cluster, signal);
    refuse(refusal, list);
    const apps = list.state === 'ok' ? list.items : [];
    engines.push({ absent: refusal === 'kind_unknown', wrong: apps.flatMap(wrongOf), total: apps.length, floor: incomplete !== undefined || list.state === 'unreadable' });
  }
  if (tool !== 'argocd') {
    const { list, cut, refusal } = await getFlux(cluster, signal);
    refuse(refusal, list);
    const objects = list.state === 'ok' ? list.items : [];
    engines.push({ absent: refusal === 'kind_unknown', wrong: objects.flatMap(wrongOfFlux), total: objects.length, floor: cut === true });
  }
  const state = stateOf(engines);
  // The ApplicationSets are in the report alone, which lists the cluster again:
  // it is asked for only where all the rest is fine.
  if (tool === 'flux' || engines[0]?.absent === true || (state.level !== undefined && state.level !== 'ok')) return state;
  const report = await getReport(cluster, signal).catch((error: unknown) => {
    if (signal.aborted) throw error;
    return undefined;
  });
  return stateOfReport(report) ?? state;
}

/** What the report adds to Applications that are all fine, or nothing. */
export function stateOfReport(answer: ReportAnswer | undefined): ExtensionState | undefined {
  const view = answer?.view;
  if (view === undefined) return { level: 'unknown', text: 'ApplicationSets not read' };
  if (view.setFailing > 0) return { level: 'bad', text: `${view.setFailing.toLocaleString('en-US')} ${view.setFailing === 1 ? 'ApplicationSet' : 'ApplicationSets'} failing` };
  const areas = view.areas.filter((area) => area.served !== false);
  const unread = areas.find((area) => area.unavailable !== undefined);
  if (unread !== undefined) return { level: 'unknown', text: `${unread.name} not read` };
  return areas.some((area) => area.note !== undefined) ? { level: 'unknown', text: 'Partly read' } : undefined;
}

export function stateOf(engines: readonly Engine[]): ExtensionState {
  const here = engines.filter((one) => !one.absent);
  if (here.length === 0) return { level: 'off', text: 'Not installed' };
  const parts = new Map<string, ListPart>();
  for (const { level, word } of here.flatMap((one) => one.wrong)) {
    const key = `${level} ${word}`;
    parts.set(key, { key, level, label: word, count: (parts.get(key)?.count ?? 0) + 1 });
  }
  return summaryOf({
    parts: [...parts.values()].sort((a, b) => b.count - a.count),
    total: here.reduce((sum, one) => sum + one.total, 0),
    floor: here.some((one) => one.floor),
    noun: 'applications',
    one: 'application',
    calm: 'synced',
  });
}

/** A refusal the page draws in place of the list is an error here: the tile says it. */
function refuse(refusal: Refusal | undefined, list: { state: string; reason?: { message: string } }): void {
  if (refusal === undefined || refusal === 'kind_unknown') return;
  throw new ApiError(refusal === 'list_forbidden' ? 403 : 502, list.reason?.message ?? refusal, { code: refusal });
}

function healthLevel(health: string): Level {
  if (health === 'Progressing') return 'busy';
  if (health === 'Unknown') return 'unknown';
  const tone = tileToneOf(health, HEALTH_TONE);
  return tone === 'ok' || tone === 'warn' || tone === 'bad' ? tone : 'unknown';
}

/** What is off about an Application, each in a word. Of one that is synced and healthy, nothing. */
export function wrongOf(app: Application): { level: Level; word: string }[] {
  const health = healthLevel(app.health);
  return [
    ...(app.condition === undefined ? [] : [{ level: 'bad' as const, word: spoken(app.condition.type) }]),
    ...(health === 'ok' ? [] : [{ level: health, word: app.health === '' ? 'Health not reported' : app.health === 'Unknown' ? 'Health unknown' : spoken(app.health) }]),
    ...(app.sync === 'Synced' ? [] : app.sync === 'OutOfSync' ? [{ level: 'warn' as const, word: 'Out of sync' }] : [{ level: 'unknown' as const, word: app.sync === '' ? 'Sync not reported' : app.sync === 'Unknown' ? 'Sync unknown' : spoken(app.sync) }]),
    ...(app.deleting ? [{ level: 'warn' as const, word: 'Deleting' }] : []),
  ];
}

export function wrongOfFlux(row: FluxObject): { level: Level; word: string }[] {
  return [
    ...(row.stalled ? [{ level: 'bad' as const, word: 'Stalled' }] : []),
    ...(row.ready === 'True' ? [] : row.ready === 'False' ? [{ level: 'bad' as const, word: 'Not ready' }] : [{ level: 'unknown' as const, word: 'Ready unknown' }]),
    ...(row.suspended ? [{ level: 'warn' as const, word: 'Suspended' }] : []),
    ...(row.deleting ? [{ level: 'warn' as const, word: 'Deleting' }] : []),
  ];
}
