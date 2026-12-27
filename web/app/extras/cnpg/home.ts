import type { ExtensionHomeFigure } from '@kubetower/ui';

import { getHome, type Home } from './data';

/** What Postgres says on the extras' home: the worst its Clusters say of themselves, and how many say it. */
export function figureOf(h: Home): ExtensionHomeFigure {
  if (h.uncounted === true) return { level: 'unknown', partial: true };
  const said: readonly (readonly [ExtensionHomeFigure['level'], number, string])[] = [
    ['bad', h.degraded, 'degraded'],
    ['bad', h.archiveFailing, 'archive failing'],
    ['bad', h.backupFailed, 'backup failed'],
    ['bad', h.certsExpired, 'cert expired'],
    ['warn', h.backupLate, 'late backup'],
    ['warn', h.certsExpiring, 'certs expiring'],
    ['busy', h.switchover, 'switchover'],
    ['busy', h.progressing, 'in progress'],
    ['ok', h.healthy, 'healthy'],
  ];
  const [level, count, label] = said.find(([, many]) => many > 0) ?? ['off', 0, 'clusters'];
  const within = h.namespace === undefined ? {} : { within: h.namespace };
  if (h.complete) return { level, figure: String(count), label, ...within };
  return { level: level === 'ok' || level === 'off' ? 'unknown' : level, figure: `≥ ${String(count)}`, label, partial: true, ...within };
}

export const homeFigure = async (cluster: string): Promise<ExtensionHomeFigure> => figureOf(await getHome(cluster));
