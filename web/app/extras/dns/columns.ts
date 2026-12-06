import type { ExtensionCell } from '@kubetower/ui';

import { KEY, isRefused, sharedStats, type Span, type Stats } from './data';
import { SERVFAIL_BAD, SERVFAIL_WARN, percent, rate, stateWord, toneOf } from './model';

/** The columns' span: the panel line's, the shortest the page offers. */
export const COLUMN_SPAN: Span = '15m';

type Cells = Readonly<Record<string, ExtensionCell>>;

/** Where CoreDNS runs when the read could not say: kubeadm's, kind's and most
 *  distributions' namespace. */
const DNS_NAMESPACE = 'kube-system';

/**
 * One cell per CoreDNS pod `stats` names, keyed `namespace/pod`; every other row has none.
 * Outside `read` each named pod gets the page's word for the state under SERVFAIL %
 * ("Prometheus absent", "Unreadable", "No metrics") and `-` under QPS, the word and its
 * reason on hover. A read whose pod lookup failed names no pod: the word then goes on
 * every row of kube-system (`kube-system/*`) rather than the columns going away, as
 * they do when the cluster has no CoreDNS. Each figure carries its `value`, which the
 * column sorts by.
 */
export function cellsFrom(cluster: string, stats: Stats, figure: 'qps' | 'servfail'): Cells {
  const href = `/c/${encodeURIComponent(cluster)}/x/${KEY}?span=${COLUMN_SPAN}`;
  const word = stateWord(stats);
  const said = (): ExtensionCell => {
    const hint = stats.detail ? `${word ?? ''}: ${stats.detail}` : (word ?? '');
    // The word once, under SERVFAIL %, the wider heading; QPS says `-`, the same hover.
    return { text: figure === 'qps' ? '-' : (word ?? ''), hint, href, ...(stats.state === 'unreadable' ? { tone: 'warn' } : {}) };
  };
  if (stats.namespace === undefined || stats.namespace === '') {
    return stats.state === 'unreadable' ? { [`${DNS_NAMESPACE}/*`]: said() } : {};
  }
  const out: Record<string, ExtensionCell> = {};
  for (const pod of stats.pods) {
    const key = `${stats.namespace}/${pod.pod}`;
    const f = pod.figures;
    if (word !== null) {
      out[key] = said();
    } else if (f === null) {
      out[key] = { text: '-', hint: 'No series for this pod', href };
    } else if (figure === 'qps') {
      out[key] = { text: rate(f.qps), hint: `${rate(f.qps)} queries per second, last ${COLUMN_SPAN}`, href, value: f.qps };
    } else {
      const tone = toneOf('servfail', f);
      out[key] = {
        text: percent(f.servfail),
        hint: `SERVFAIL share, last ${COLUMN_SPAN}; amber above ${percent(SERVFAIL_WARN)}, red above ${percent(SERVFAIL_BAD)}`,
        href,
        // No share (no answers) has no value: it sorts last, as an absent figure does.
        ...(f.servfail === null ? {} : { value: f.servfail }),
        ...(tone === 'none' ? {} : { tone }),
      };
    }
  }
  return out;
}

/**
 * The columns' read of `stats`. A refusal rejects, and the core draws no column:
 * nobody is shown a state of pods they may not list. Any other failure is the
 * unreadable state, on kube-system's rows, so that a refetch that failed replaces
 * the figures drawn rather than leaving them.
 */
async function columnStats(cluster: string): Promise<Stats> {
  try {
    return await sharedStats(cluster, COLUMN_SPAN);
  } catch (error) {
    if (isRefused(error)) throw error;
    return { state: 'unreadable', detail: error instanceof Error ? error.message : String(error), span: COLUMN_SPAN, pods: [], upstreams: [] };
  }
}

/** The QPS column: one read of `stats`, shared with the SERVFAIL column. */
export async function qpsCells(list: { cluster: string; kind: string }): Promise<Cells> {
  return cellsFrom(list.cluster, await columnStats(list.cluster), 'qps');
}

/** The SERVFAIL % column: the same read as QPS. */
export async function servfailCells(list: { cluster: string; kind: string }): Promise<Cells> {
  return cellsFrom(list.cluster, await columnStats(list.cluster), 'servfail');
}
