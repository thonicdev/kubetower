import type { ExtensionState } from '@kubetower/ui';

import { getOverview, type Overview } from './data';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getOverview(cluster, { ns: '', show: '', q: '', offset: 0 }, signal, true));

/** A cluster without a policy is open, which is a choice and no fault; a plugin that enforces none is said, as on the page. */
export function stateOf({ cni, complete, notes, cilium, summary, unevaluated }: Pick<Overview, 'cni' | 'complete' | 'notes' | 'cilium' | 'summary' | 'unevaluated'>): ExtensionState {
  const ge = complete ? '' : '≥ ';
  const policies = (n: number): string => `${ge}${n.toLocaleString('en-US')} ${n === 1 && complete ? 'policy' : 'policies'}`;
  if (cni.enforces === 'no') return { level: 'bad', text: `Not enforced: ${cni.name}` };
  if (summary.idle > 0) return { level: 'warn', text: `${policies(summary.idle)} selecting nothing` };
  if (unevaluated.length > 0) return { level: 'warn', text: `${String(unevaluated.length)} ${unevaluated.length === 1 ? 'kind' : 'kinds'} not evaluated` };
  if (!complete) return { level: 'unknown', text: policies(summary.policies) };
  if (notes.length > 0 || (cilium?.notEvaluated ?? []).length > 0) return { level: 'unknown', text: 'Partly read' };
  if (summary.policies === 0) return { text: 'No policies' };
  return { level: cni.enforces === 'yes' ? 'ok' : 'unknown', text: policies(summary.policies) };
}
