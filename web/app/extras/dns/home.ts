import type { ExtensionState } from '@kubetower/ui';

import { DEFAULT_SPAN, getStats, type Stats } from './data';
import { P99_BAD, P99_WARN, SERVFAIL_BAD, SERVFAIL_WARN, TILE_LABEL, format, millis, percent, podBars, rate, stateWord, toneOf, upstreamBars, type Tone } from './model';
import { zoneTone } from './zones';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getStats(cluster, DEFAULT_SPAN, signal));

export function stateOf(stats: Stats): ExtensionState {
  const word = stateWord(stats);
  // CoreDNS is there and nothing measures it: that is not known, where no CoreDNS is an answer.
  const unmeasured = stats.state === 'empty' && (stats.namespace ?? '') !== '';
  if (word !== null) return { level: stats.state === 'unreadable' || unmeasured ? 'unknown' : 'off', text: word };
  const now = stats.now;
  const upstreams = upstreamBars(stats, 'qps', false);
  const silent = upstreams.filter((bar) => bar.word !== undefined).length;
  const zones = stats.zones ?? [];
  // What the page draws in amber or in red under its tiles, by the same functions.
  const under = (tone: 'warn' | 'bad'): string | undefined => {
    const [share, slow] = tone === 'bad' ? [SERVFAIL_BAD, P99_BAD] : [SERVFAIL_WARN, P99_WARN];
    const past = (all: readonly Tone[]): number => all.filter((one) => one === tone).length;
    const rows: readonly [string, number, string][] = [
      [`Errors > ${percent(share)}`, past(upstreams.filter((bar) => bar.word === undefined).map((bar) => bar.tone)), 'upstream'],
      ...(['servfail', 'p99'] as const).flatMap((key): [string, number, string][] => {
        const over = `${TILE_LABEL[key]} > ${key === 'p99' ? millis(slow) : percent(share)}`;
        return [
          [over, past(podBars(stats, key, false).map((bar) => bar.tone)), 'pod'],
          [over, past(zones.map((zone) => zoneTone(key, zone))), 'zone'],
        ];
      }),
    ];
    const found = rows.find(([, count]) => count > 0);
    return found === undefined ? undefined : `${found[0]}: ${String(found[1])} ${found[2]}${found[1] === 1 ? '' : 's'}`;
  };
  const figures = (['servfail', 'p99'] as const).map((key) => ({ tone: toneOf(key, now), text: `${TILE_LABEL[key]} ${format(key, (key === 'p99' ? now?.p99 : now?.servfail) ?? null)}` }));
  for (const tone of ['bad', 'warn'] as const) {
    const wrong = figures.find((one) => one.tone === tone);
    if (wrong !== undefined) return { level: tone, text: wrong.text };
    if (tone === 'bad' && silent > 0) return { level: 'bad', text: `${String(silent)} ${silent === 1 ? 'upstream' : 'upstreams'} not answering` };
    const row = under(tone);
    if (row !== undefined) return { level: tone, text: row };
  }
  const whole = now !== undefined && now.servfail !== null && now.p99 !== null && (stats.partial ?? '') === '' && (stats.zonesFailed ?? '') === '' && (stats.zonesLeftOut ?? 0) === 0 && stats.pods.every((pod) => pod.figures !== null);
  if (now === undefined) return { level: 'unknown', text: 'Not read' };
  return whole ? { level: 'ok', text: `${rate(now.qps)} QPS` } : { level: 'unknown', text: 'Partial' };
}
