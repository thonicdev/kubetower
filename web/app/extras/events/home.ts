import type { ExtensionState, Level } from '@kubetower/ui';

import { DEFAULT_WINDOW, getPage, type Answer } from './data';
import { TILE_LABEL, figure, sourceOf, type TileKey } from './model';

/** The page's figures and how bad one above none is, the gravest first. */
const FIGURES = [
  ['crashLoop', 'bad'],
  ['oomKilled', 'bad'],
  ['failedScheduling', 'warn'],
  ['warnings', 'warn'],
] as const satisfies readonly (readonly [TileKey, Level])[];

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getPage(cluster, DEFAULT_WINDOW, signal));

/** None counted is calm, and never the proof that all is well: it has no level. */
export function stateOf({ tiles, sources }: Pick<Answer, 'tiles' | 'sources'>): ExtensionState {
  for (const [key, level] of FIGURES) {
    const { state, count } = tiles[key];
    if (state !== 'read' || count === 0) continue;
    const label = key === 'warnings' ? (count === 1 ? 'warning' : 'warnings') : TILE_LABEL[key];
    return { level, text: `${sourceOf(key, sources).complete ? '' : '≥ '}${figure(count)} ${label}` };
  }
  const states = FIGURES.map(([key]) => tiles[key].state);
  if (states.every((state) => state === 'read') && FIGURES.every(([key]) => sourceOf(key, sources).complete)) return { text: 'No warnings' };
  if (states.includes('read')) return { level: 'unknown', text: 'Partly read' };
  return { level: 'unknown', text: states.every((state) => state === 'denied') ? 'Refused' : 'Not read' };
}
