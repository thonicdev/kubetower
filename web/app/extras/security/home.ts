import { graver, summaryOf, type ExtensionState } from '@kubetower/ui';

import { getCluster, getOverview, type Counts, type Findings, type Overview, type Source, type Workload } from './data';
import { supplySources } from './SbomCells';

/** The page draws the reports of the cluster itself under the workloads: they
 *  are read too, but where the workloads are in red already. */
export async function home(cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  const state = stateOf(await getOverview(cluster, '', signal));
  if (state.level === 'off' || state.level === 'bad') return state;
  const reports = await getCluster(cluster, signal).catch((error: unknown) => {
    if (signal.aborted) throw error;
    return undefined;
  });
  return graver(state, stateOfCluster(reports));
}

const notRead = (s: Source): boolean => s.state === 'denied' || s.state === 'unreadable' || (s.state === 'read' && !s.complete);

/** What the cluster's own reports add, in the colors their rows have, or nothing. */
export function stateOfCluster(reports: Pick<Findings, 'sources' | 'totals'> | undefined): ExtensionState | undefined {
  if (reports === undefined) return { level: 'unknown', text: 'Cluster reports not read' };
  const { sources, totals } = reports;
  const ge = sources.some(notRead) ? '≥ ' : '';
  for (const [key, level] of [['critical', 'bad'], ['high', 'warn'], ['medium', 'warn']] as const) {
    if (totals[key] > 0) return { level, text: `${ge}${totals[key].toLocaleString('en-US')} ${key} in the cluster` };
  }
  return ge === '' ? undefined : { level: 'unknown', text: 'Cluster reports not read' };
}

/** The page's tiles by the colors it gives them. A workload no report covers is not scanned, and never clean. */
export function stateOf(o: Overview): ExtensionState {
  if (!o.operator) return { level: 'off', text: 'trivy-operator absent' };
  const unread = [...o.sources, ...supplySources(o)].some(notRead);
  const scanner = o.sources.find((s) => s.kind === 'vulnerabilityreports');
  // The checks a row counts in red, or in amber.
  const checks = (of: (c: Counts) => boolean): number => o.workloads.filter((w: Workload) => w.config !== null && of(w.config)).length;
  const grave = (c: Counts): boolean => c.critical + c.high > 0;
  return summaryOf({
    parts: [
      { key: 'critical', level: 'bad', label: 'Critical', count: o.totals.critical },
      { key: 'secrets', level: 'bad', label: o.secretCount === 1 ? 'Workload with secrets' : 'Workloads with secrets', count: o.secretCount },
      { key: 'unsigned', level: 'bad', label: 'Signature failed', count: o.signatureFailed ?? 0 },
      { key: 'exposed', level: 'bad', label: 'Exposed', count: o.exposedCount },
      { key: 'checks', level: 'bad', label: 'With failed checks', count: checks(grave) },
      { key: 'high', level: 'warn', label: 'High', count: o.totals.high },
      { key: 'medium', level: 'warn', label: 'Medium', count: o.totals.medium },
      { key: 'lesser', level: 'warn', label: 'With failed checks', count: checks((c) => !grave(c) && c.medium + c.low + c.unknown > 0) },
      // The worst come first: those not scanned are what was cut.
      { key: 'capped', level: 'unknown', label: `${o.workloads.length.toLocaleString('en-US')} of ${o.total.toLocaleString('en-US')} workloads`, count: o.capped ? 1 : 0, all: true },
      { key: 'off', level: 'unknown', label: 'Not scanned', count: scanner === undefined || scanner.state === 'absent' || scanner.state === 'off' ? 1 : 0, all: true },
      { key: 'unscanned', level: 'unknown', label: 'Not scanned', count: o.workloads.filter((w) => w.scanned === undefined).length },
    ],
    total: o.total,
    floor: unread,
    noun: 'workloads',
    one: 'workload',
    calm: 'clean',
  });
}
