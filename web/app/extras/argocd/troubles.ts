import type { Level, Trouble } from '@kubetower/ui';

import type { Application } from './data';
import { LINE, healthLevel, joinedOf } from './figures';
import { NOT_REPORTED, spoken } from './words';

/** A word in plain words. `Unknown` and `not reported` say what they are
 *  about, because the sync and the health both have them. */
const SYNC_LABEL: Readonly<Record<string, string>> = {
  OutOfSync: 'Out of sync',
  Synced: 'Synced',
  Unknown: 'Sync unknown',
  [NOT_REPORTED]: 'Sync not reported',
};

const HEALTH_LABEL: Readonly<Record<string, string>> = {
  Unknown: 'Health unknown',
  [NOT_REPORTED]: 'Health not reported',
};

export const syncWord = (app: Application) => (app.sync === '' ? NOT_REPORTED : app.sync);
export const healthWord = (app: Application) => (app.health === '' ? NOT_REPORTED : app.health);

export const syncLabel = (word: string) => SYNC_LABEL[word] ?? spoken(word);
export const healthLabel = (word: string) => HEALTH_LABEL[word] ?? spoken(word);
export const syncLevel = (sync: string): Level => LINE[joinedOf(sync)];

/** What a sync that did not succeed answered. */
function failureOf(app: Application): string | undefined {
  const last = app.lastSync;
  if (last === undefined || (last.phase !== 'Failed' && last.phase !== 'Error')) return undefined;
  return last.message === undefined || last.message === '' ? undefined : `sync ${last.phase.toLowerCase()}: ${last.message}`;
}

/**
 * What is off about an Application, each in a word, with Argo CD's own
 * sentence about it: an error condition's, a failed sync's, the health's, or
 * how many resources differ. Of one that is synced and healthy, nothing.
 */
export function troublesOf(app: Application): Trouble[] {
  const health = healthLevel(app.health);
  const failure = failureOf(app);
  const n = app.outOfSyncCount ?? 0;
  const differ = n === 0 ? undefined : `${String(n)} ${n === 1 ? 'resource differs' : 'resources differ'} from git`;
  return [
    ...(app.condition === undefined ? [] : [{ level: 'bad' as const, word: spoken(app.condition.type), more: app.condition.message }]),
    ...(health === 'ok' ? [] : [{ level: health, word: healthLabel(healthWord(app)), more: failure ?? app.healthMessage }]),
    ...(app.sync === 'Synced' ? [] : [{ level: syncLevel(app.sync), word: syncLabel(syncWord(app)), more: failure ?? differ }]),
    ...(app.deleting ? [{ level: 'warn' as const, word: 'Deleting' }] : []),
  ];
}
