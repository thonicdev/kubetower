import { summaryOf, type ExtensionState, type Level, type ListPart } from '@kubetower/ui';

import { CnpgProblem, backupsRead, getOverview, type Overview, type Summary } from './data';
import { clusterLevel } from './figures';

/** The filters, as the head and the address name them. */
export const FILTERS = ['degraded', 'switchover', 'progressing', 'healthy', 'archive', 'backupFailed', 'certExpired', 'backup', 'certs', 'none'] as const;
export type Filter = '' | (typeof FILTERS)[number];

/** Whether a cluster is one of those a filter keeps. */
export function matches(s: Summary, f: Filter): boolean {
  switch (f) {
    case 'degraded':
      return s.health === 'degraded' || s.health === 'failing';
    case 'archive':
      return s.archive.state === 'failing';
    case 'backupFailed':
      return s.backup.state === 'failing';
    case 'backup':
      return s.backup.late;
    case 'certExpired':
      return s.certs.state === 'bad';
    case 'certs':
      return s.certs.state === 'warn' || s.certs.state === 'bad';
    case 'none':
      return s.backup.state === 'none';
    case '':
      return true;
    default:
      return s.health === f;
  }
}

/** None of several clusters is backed up: said once for all of them. */
export const isBare = (o: Overview): boolean => o.complete && o.clusters.length > 1 && o.clusters.every((s) => s.backup.state === 'none');

/** What the head counts, each a filter. */
export function parts(o: Overview): ListPart[] {
  const bare = isBare(o);
  const part = (key: Exclude<Filter, ''>, level: Level, label: string): ListPart => ({ key, level, label, count: o.clusters.filter((s) => matches(s, key)).length });
  return [
    part('degraded', 'bad', 'Degraded'),
    part('archive', 'bad', 'Archive failing'),
    part('backupFailed', 'bad', 'Backup failed'),
    part('certExpired', 'bad', 'Cert expired'),
    part('backup', 'warn', `Backup > ${o.staleAfterHours === 24 ? '1 day' : `${String(o.staleAfterHours)} h`}`),
    part('certs', 'warn', `Certs < ${String(o.certWarnDays)} days`),
    part('switchover', 'busy', 'Switchover'),
    part('progressing', 'busy', 'In progress'),
    part('healthy', 'ok', 'Healthy'),
    { ...part('none', 'off', bare ? 'None backed up' : 'Not backed up'), all: bare },
  ];
}

export const calm = (o: Overview): string | undefined => (o.clusters.every((s) => clusterLevel(s) === 'ok') ? 'healthy' : undefined);

/** What says that the operator is not there. Any other code is a read that failed, and tells nothing of it. */
const ABSENT: ReadonlySet<string> = new Set(['kind_unknown', 'kind_not_served']);

export async function home(cluster: string, signal: AbortSignal): Promise<ExtensionState> {
  try {
    return stateOf(await getOverview(cluster, signal));
  } catch (error) {
    if (error instanceof CnpgProblem && ABSENT.has(error.code)) return { level: 'off', text: 'Not installed' };
    throw error;
  }
}

/** What its page notes under the head: a kind that is not served says nothing. */
const unread = ({ sources }: Overview): string | undefined =>
  !backupsRead(sources) ? 'Backups not read' : sources.some((s) => s.state === 'refused' || s.state === 'failed' || (s.state === 'read' && !s.complete)) ? 'Partly read' : undefined;

export const stateOf = (o: Overview): ExtensionState =>
  summaryOf({
    // The head has no filter for it, and the tile of such a cluster is amber.
    parts: [...parts(o), { key: 'never', level: 'warn', label: 'Never backed up', count: o.clusters.filter((s) => s.backup.state === 'never').length }],
    total: o.clusters.length,
    floor: !o.complete,
    noun: 'clusters',
    one: 'cluster',
    calm: calm(o),
    unread: unread(o),
  });
