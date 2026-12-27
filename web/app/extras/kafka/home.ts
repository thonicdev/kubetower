import type { ExtensionHomeFigure } from '@kubetower/ui';

import { getHome, type Home } from './data';

/** What Kafka Explorer says on the extras' home: the worst state its clusters are in, and how many are. */
export function figureOf(h: Home): ExtensionHomeFigure {
  if (h.uncounted === true) return { level: 'unknown', partial: true };
  const said: readonly (readonly [ExtensionHomeFigure['level'], number, string])[] = [
    ['bad', h.notReady, 'not ready'],
    ['warn', h.warned, 'with warnings'],
    // The operator has written nothing of it yet.
    ['unknown', h.unknown, 'no status'],
    ['ok', h.ready, 'ready'],
    ['off', h.paused, 'paused'],
  ];
  const [level, count, label] = said.find(([, many]) => many > 0) ?? ['off', 0, 'clusters'];
  const within = h.namespace === undefined ? {} : { within: h.namespace };
  if (h.complete) return { level, figure: String(count), label, ...within };
  return { level: level === 'ok' || level === 'off' ? 'unknown' : level, figure: `≥ ${String(count)}`, label, partial: true, ...within };
}

export const homeFigure = async (cluster: string): Promise<ExtensionHomeFigure> => figureOf(await getHome(cluster));
