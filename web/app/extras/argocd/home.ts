import { ApiError, graver, secondRead, summaryOf, type ExtensionState, type Level, type ListPart } from '@kubetower/ui';

import { getDelivery, type Refusal } from './data';
import { getFlux, type Flux, type FluxObject } from './flux';
import { getReport, type ReportAnswer } from './report';
import { DEFAULT_SETTINGS, getSettings } from './settings';
import { troublesOf } from './troubles';

/** One engine: what is wrong with each thing it applies, in words, and how much of it was read. */
interface Engine {
  absent: boolean;
  wrong: readonly { level: Level; word: string }[];
  total: number;
  floor: boolean;
}

/** The engines its page draws, by the same setting: one that is absent is not mentioned beside the other. */
export async function home(cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  const since = Date.now();
  const { tool } = await getSettings(cluster, signal).catch(() => DEFAULT_SETTINGS);
  const engines: Engine[] = [];
  if (tool !== 'flux') {
    const { list, incomplete, refusal } = await getDelivery(cluster, signal);
    refuse(refusal, list);
    const apps = list.state === 'ok' ? list.items : [];
    engines.push({ absent: refusal === 'kind_unknown', wrong: apps.flatMap(troublesOf), total: apps.length, floor: incomplete !== undefined || list.state === 'unreadable' });
  }
  const argoHere = engines[0]?.absent === false;
  // The ApplicationSets are in the report alone, which lists the cluster again:
  // it is asked for only where Argo CD is present and not in red already, and
  // beside Flux so a Flux that never answers does not use up the time left.
  const needReport = tool !== 'flux' && argoHere && stateOf(engines).level !== 'bad';
  const reportAbort = new AbortController();
  const onAbort = () => reportAbort.abort(signal.reason);
  // Left already, and no event will say so.
  signal.throwIfAborted();
  if (needReport) signal.addEventListener('abort', onAbort, { once: true });
  const reportRead = needReport
    ? secondRead((own) => getReport(cluster, own), since, reportAbort.signal).then(
        (answer) => ({ ok: true as const, answer }),
        (error: unknown) => ({ ok: false as const, error }),
      )
    : undefined;
  // What Argo CD said stands where Flux is refused, fails or is late.
  let unread: ExtensionState | undefined;
  try {
    if (tool !== 'argocd') {
      const read = async (own: AbortSignal) => engineOfFlux(await getFlux(cluster, own));
      const flux = argoHere ? await secondRead(read, since, signal) : await read(signal);
      if (flux === undefined) unread = { level: 'unknown', text: 'Flux not read' };
      else engines.push(flux);
    }
    const state = graver(stateOf(engines), unread);
    if (reportRead === undefined || state.level === 'bad') return state;
    const report = await reportRead;
    if (!report.ok) throw report.error;
    return graver(state, stateOfReport(report.answer));
  } finally {
    signal.removeEventListener('abort', onAbort);
    reportAbort.abort();
  }
}

function engineOfFlux({ list, cut, refusal }: Flux): Engine {
  refuse(refusal, list);
  const objects = list.state === 'ok' ? list.items : [];
  return { absent: refusal === 'kind_unknown', wrong: objects.flatMap(wrongOfFlux), total: objects.length, floor: cut === true };
}

/** What the report adds to the Applications, or nothing. */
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

export function wrongOfFlux(row: FluxObject): { level: Level; word: string }[] {
  return [
    ...(row.stalled ? [{ level: 'bad' as const, word: 'Stalled' }] : []),
    ...(row.ready === 'True' ? [] : row.ready === 'False' ? [{ level: 'bad' as const, word: 'Not ready' }] : [{ level: 'unknown' as const, word: 'Ready unknown' }]),
    ...(row.suspended ? [{ level: 'warn' as const, word: 'Suspended' }] : []),
    ...(row.deleting ? [{ level: 'warn' as const, word: 'Deleting' }] : []),
  ];
}
