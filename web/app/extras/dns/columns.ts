import type { ExtensionCell } from '@kubetower/ui';

import { KEY, sharedStats, type Span, type Stats } from './data';
import { SERVFAIL_BAD, SERVFAIL_WARN, percent, rate, toneOf } from './model';

/** The columns' span: the panel line's, the shortest the page offers. */
export const COLUMN_SPAN: Span = '15m';

type Cells = Readonly<Record<string, ExtensionCell>>;

/** One cell per CoreDNS pod `stats` names, keyed `namespace/pod`; every other row has none. */
export function cellsFrom(cluster: string, stats: Stats, figure: 'qps' | 'servfail'): Cells {
  if (stats.state !== 'read' || stats.namespace === undefined || stats.namespace === '') return {};
  const href = `/c/${encodeURIComponent(cluster)}/x/${KEY}?span=${COLUMN_SPAN}`;
  const out: Record<string, ExtensionCell> = {};
  for (const pod of stats.pods) {
    const key = `${stats.namespace}/${pod.pod}`;
    const f = pod.figures;
    if (f === null) {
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
