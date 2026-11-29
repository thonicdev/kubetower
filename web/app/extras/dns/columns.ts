import type { ExtensionCell } from '@kubetower/ui';

import { KEY, sharedStats, type Span, type Stats } from './data';
import { SERVFAIL_BAD, SERVFAIL_WARN, percent, rate, stateWord, toneOf } from './model';

/** The columns' span: the panel line's, the shortest the page offers. */
export const COLUMN_SPAN: Span = '15m';

type Cells = Readonly<Record<string, ExtensionCell>>;

/** A state in one word, narrow enough for a figure's column. */
const CELL_WORD: Partial<Record<Stats['state'], string>> = { 'no-prometheus': 'Absent', unreadable: 'Failed', empty: 'No data' };

/**
 * One cell per CoreDNS pod `stats` names, keyed `namespace/pod`; every other row has none.
 * Outside `read` each named pod gets one word under SERVFAIL % ("Absent",
 * "Failed", "No data") and `-` under QPS, the page's state and its reason on hover. A read the route refused or
 * failed rejects, and the core then draws no column: no pod is known to mark.
 */
export function cellsFrom(cluster: string, stats: Stats, figure: 'qps' | 'servfail'): Cells {
  if (stats.namespace === undefined || stats.namespace === '') return {};
  const href = `/c/${encodeURIComponent(cluster)}/x/${KEY}?span=${COLUMN_SPAN}`;
  const word = stateWord(stats);
  const out: Record<string, ExtensionCell> = {};
  for (const pod of stats.pods) {
    const key = `${stats.namespace}/${pod.pod}`;
    const f = pod.figures;
    if (word !== null) {
      const hint = stats.detail ? `${word}: ${stats.detail}` : word;
      // The word once, under SERVFAIL %, the wider heading; QPS says `-`, the same hover.
      const text = figure === 'qps' ? '-' : (CELL_WORD[stats.state] ?? word);
      out[key] = { text, hint, href, ...(stats.state === 'unreadable' ? { tone: 'warn' } : {}) };
    } else if (f === null) {
      out[key] = { text: '-', hint: 'No series for this pod', href };
    } else if (figure === 'qps') {
      out[key] = { text: rate(f.qps), hint: `${rate(f.qps)} queries per second, last ${COLUMN_SPAN}`, href };
    } else {
      const tone = toneOf('servfail', f);
      out[key] = {
        text: percent(f.servfail),
        hint: `SERVFAIL share, last ${COLUMN_SPAN}; amber above ${percent(SERVFAIL_WARN)}, red above ${percent(SERVFAIL_BAD)}`,
        href,
        ...(tone === 'none' ? {} : { tone }),
      };
    }
  }
  return out;
}

/** The QPS column: one read of `stats`, shared with the SERVFAIL column. */
export async function qpsCells(list: { cluster: string; kind: string }): Promise<Cells> {
  return cellsFrom(list.cluster, await sharedStats(list.cluster, COLUMN_SPAN), 'qps');
}

/** The SERVFAIL % column: the same read as QPS. */
export async function servfailCells(list: { cluster: string; kind: string }): Promise<Cells> {
  return cellsFrom(list.cluster, await sharedStats(list.cluster, COLUMN_SPAN), 'servfail');
}
