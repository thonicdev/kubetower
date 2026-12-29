import type { ExtensionState } from '@kubetower/ui';

import { getPage, type Page } from './data';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getPage(cluster, '', signal, true));

/** What is over-provisioned costs, and puts nothing at risk. */
export function stateOf(page: Pick<Page, 'ready' | 'headline' | 'window' | 'partial' | 'workloads'>): ExtensionState {
  const h = page.headline;
  if (!page.ready || h === null) return { level: 'unknown', text: 'Not measured' };
  const ge = page.partial === '' ? '' : '≥ ';
  if (h.atRisk > 0) return { level: 'bad', text: `${ge}${h.atRisk.toLocaleString('en-US')} at risk` };
  if (h.worth > 0) return { level: 'warn', text: `${ge}${h.worth.toLocaleString('en-US')} worth a look` };
  // On one sample a pod, with no history, nothing at risk was found and nothing is proven.
  if (page.window === 'no-prometheus') return { level: 'unknown', text: 'Prometheus absent' };
  const count = page.workloads ?? 0;
  if (count === 0 && ge === '') return { text: 'No workloads' };
  return { level: ge === '' && page.window === 'read' ? 'ok' : 'unknown', text: `${ge}${count.toLocaleString('en-US')} ${count === 1 && ge === '' ? 'workload' : 'workloads'}` };
}
