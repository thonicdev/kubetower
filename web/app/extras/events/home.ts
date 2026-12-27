import type { ExtensionHomeFigure } from '@kubetower/ui';

import { getHome, type Home } from './data';

/** What Event Intelligence says on the extras' home: the Warnings of the last hour. */
export function figureOf(h: Home): ExtensionHomeFigure {
  if (h.uncounted === true) return { level: 'unknown', partial: true };
  const label = h.warnings === 1 && h.complete ? 'warning, 1 h' : 'warnings, 1 h';
  const within = h.namespace === undefined ? {} : { within: h.namespace };
  // None counted is calm: it is not the proof that all is well.
  if (h.complete) return { level: h.warnings > 0 ? 'warn' : 'off', figure: String(h.warnings), label, ...within };
  return { level: h.warnings > 0 ? 'warn' : 'unknown', figure: `≥ ${String(h.warnings)}`, label, partial: true, ...within };
}

export const homeFigure = async (cluster: string): Promise<ExtensionHomeFigure> => figureOf(await getHome(cluster));
