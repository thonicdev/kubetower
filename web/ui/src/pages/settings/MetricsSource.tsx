import type { ReactNode } from 'react';

import { DetailTip } from '../../components/DetailTip';
import { Pill } from '../../components/Pill';
import { NO_METRICS } from '../../state/NoMetrics';
import type { MetricsSource } from './data';

const ENGINE: Readonly<Record<string, string>> = {
  prometheus: 'Prometheus',
  victoriametrics: 'VictoriaMetrics',
};

/**
 * What answers for a cluster's metrics, the discovery's line a tap away.
 *
 * Three different things have three different words: nothing answers, the read
 * failed, and the answer is still on its way.
 */
export function SourceBadge({ source, failed }: { source: MetricsSource | undefined; failed: Error | null }): ReactNode {
  if (failed !== null) {
    return (
      <span data-source-state="failed">
        <Detailed text={failed.message}>
          <Pill tone="bad">not read</Pill>
        </Detailed>
      </span>
    );
  }
  if (source === undefined) {
    return (
      <span data-source-state="pending">
        <Pill neutral="muted">…</Pill>
      </span>
    );
  }
  const text = [source.address, source.detail].filter(Boolean).join('\n');
  const [state, pill] =
    source.kind === 'prometheus'
      ? (['found', <Pill tone="ok">{ENGINE[source.engine ?? 'prometheus'] ?? 'Prometheus'}</Pill>] as const)
      : source.kind === 'metrics-server'
        ? (['metrics-server', <Pill neutral="normal">metrics-server</Pill>] as const)
        : ([source.kind, <Pill neutral="muted">{NO_METRICS}</Pill>] as const);
  return (
    <span data-source-state={state}>
      <Detailed text={text}>{pill}</Detailed>
    </span>
  );
}

/** A badge with its detail a tap away, or the badge alone when there is none. */
function Detailed({ text, children }: { text: string; children: ReactNode }): ReactNode {
  return text === '' ? children : <DetailTip text={text}>{children}</DetailTip>;
}
