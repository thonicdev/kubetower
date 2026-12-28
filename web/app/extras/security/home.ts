import { summaryOf, type ExtensionState } from '@kubetower/ui';

import { getOverview, type Overview } from './data';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getOverview(cluster, '', signal));

/** The page's tiles by the colors it gives them. A workload no report covers is not scanned, and never clean. */
export function stateOf(o: Overview): ExtensionState {
  if (!o.operator) return { level: 'off', text: 'trivy-operator absent' };
  const unread = o.sources.some((s) => s.state === 'denied' || s.state === 'unreadable' || (s.state === 'read' && !s.complete));
  const scanner = o.sources.find((s) => s.kind === 'vulnerabilityreports');
  return summaryOf({
    parts: [
      { key: 'critical', level: 'bad', label: 'Critical', count: o.totals.critical },
      { key: 'secrets', level: 'bad', label: o.secretCount === 1 ? 'Workload with secrets' : 'Workloads with secrets', count: o.secretCount },
      { key: 'unsigned', level: 'bad', label: 'Signature failed', count: o.signatureFailed ?? 0 },
      { key: 'exposed', level: 'bad', label: 'Exposed', count: o.exposedCount },
      { key: 'high', level: 'warn', label: 'High', count: o.totals.high },
      { key: 'medium', level: 'warn', label: 'Medium', count: o.totals.medium },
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
