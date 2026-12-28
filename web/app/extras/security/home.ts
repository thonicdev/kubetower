import { summaryOf, type ExtensionState } from '@kubetower/ui';

import { getOverview, type Counts, type Overview, type Workload } from './data';
import { supplySources } from './SbomCells';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getOverview(cluster, '', signal));

/** The page's tiles by the colors it gives them. A workload no report covers is not scanned, and never clean. */
export function stateOf(o: Overview): ExtensionState {
  if (!o.operator) return { level: 'off', text: 'trivy-operator absent' };
  const unread = [...o.sources, ...supplySources(o)].some((s) => s.state === 'denied' || s.state === 'unreadable' || (s.state === 'read' && !s.complete));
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
