import type { Category, Reason, Verdict } from './data';

/**
 * The reasons in the order a row leads with: what the pod asks for that no
 * node can give (resources, node selector, node affinity, pod affinity,
 * spread, volumes) first, anything else after, and the control-plane taint
 * last - it explains one node, usually the same one for every pod, and says
 * nothing about this pod. The scheduler's own order is kept inside a rank.
 */
const LEAD = ['resources', 'nodeAffinity', 'podAffinity', 'spread', 'volumes'];

const controlPlane = (r: Reason) => r.category === 'taints' && /node-role\.kubernetes\.io\/(control-plane|master)/.test(r.text);

function rank(r: Reason): number {
  const lead = LEAD.indexOf(r.category);
  if (lead >= 0) return lead;
  if (controlPlane(r)) return LEAD.length + 1;
  return LEAD.length;
}

export function orderedReasons(reasons: readonly Reason[] | null | undefined): Reason[] {
  return (reasons ?? [])
    .map((r, i) => ({ r, i }))
    .sort((a, b) => rank(a.r) - rank(b.r) || a.i - b.i)
    .map(({ r }) => r);
}

/** What to say beside the word a pod is filed under: the reason of that very
 *  category, the one that refused the most nodes. One with no count refused
 *  them all, and the control-plane taint counts only alone, as the server has it. */
export function mainReason(r: { main: Category; verdict: Verdict }): Reason | undefined {
  const nodes = (reason: Reason) => (reason.nodes < 0 ? Infinity : reason.nodes);
  const filed = (r.verdict.reasons ?? []).filter((reason) => reason.category === r.main);
  const own = filed.some((reason) => !controlPlane(reason)) ? filed.filter((reason) => !controlPlane(reason)) : filed;
  return own.reduce<Reason | undefined>((most, reason) => (most === undefined || nodes(reason) > nodes(most) ? reason : most), undefined) ?? leadReason(r.verdict.reasons);
}

export function leadReason(reasons: readonly Reason[] | null | undefined): Reason | undefined {
  return orderedReasons(reasons)[0];
}
