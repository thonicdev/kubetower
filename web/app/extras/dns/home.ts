import type { ExtensionState } from '@kubetower/ui';

import { DEFAULT_SPAN, getStats, type Stats } from './data';
import { TILE_LABEL, format, rate, stateWord, toneOf, upstreamBars } from './model';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getStats(cluster, DEFAULT_SPAN, signal));

export function stateOf(stats: Stats): ExtensionState {
  const word = stateWord(stats);
  if (word !== null) return { level: stats.state === 'unreadable' ? 'unknown' : 'off', text: word };
  const now = stats.now;
  const silent = upstreamBars(stats, 'qps', false).filter((bar) => bar.word !== undefined).length;
  const figures = (['servfail', 'p99'] as const).map((key) => ({ tone: toneOf(key, now), text: `${TILE_LABEL[key]} ${format(key, (key === 'p99' ? now?.p99 : now?.servfail) ?? null)}` }));
  for (const tone of ['bad', 'warn'] as const) {
    const wrong = figures.find((one) => one.tone === tone);
    if (wrong !== undefined) return { level: tone, text: wrong.text };
    if (tone === 'bad' && silent > 0) return { level: 'bad', text: `${String(silent)} ${silent === 1 ? 'upstream' : 'upstreams'} not answering` };
  }
  const whole = now !== undefined && now.servfail !== null && now.p99 !== null && (stats.partial ?? '') === '';
  return { level: whole ? 'ok' : 'unknown', text: now === undefined ? 'Not read' : `${rate(now.qps)} QPS` };
}
