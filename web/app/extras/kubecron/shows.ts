import type { Level, ListPart } from '@kubetower/ui';

import type { CronJob } from './data';

/** What the head of the page counts, each a filter on the list, and what the
 *  extra's tile says. Failing is the collector's word: a run that failed among
 *  others that did not is no failing CronJob. */
export const SHOWS: readonly { key: string; level: Level; label: string; of: (r: CronJob) => boolean }[] = [
  { key: 'missed', level: 'bad', label: 'Missed', of: (r) => r.verdict === 'missed' },
  { key: 'failing', level: 'bad', label: 'Failing', of: (r) => r.history?.failing === true },
  { key: 'unknown', level: 'unknown', label: 'Cannot say', of: (r) => r.verdict === 'unknown' },
  { key: 'active', level: 'busy', label: 'Running now', of: (r) => r.activeCount > 0 },
  { key: 'suspended', level: 'off', label: 'Suspended', of: (r) => r.suspended },
];

export const parts = (rows: readonly CronJob[]): ListPart[] => SHOWS.map(({ key, level, label, of }) => ({ key, level, label, count: rows.filter(of).length }));
