import { summaryOf, type ExtensionState, type ListPart } from '@kubetower/ui';

import { getOverview, type Overview, type Show } from './data';

/** What is not calm, each a filter. A kind that was not read is said as one, never counted as none. */
export function parts(data: Overview): ListPart[] {
  const c = data.counts;
  const section = (key: Show, read: boolean, label: string, count: number, unread: string): ListPart =>
    read ? { key, level: 'bad', label, count } : { key, level: 'unknown', label: unread, count: 1, all: true };
  return [
    { key: 'expired', level: 'bad', label: 'Expired', count: c.expired },
    { key: 'week', level: 'bad', label: '< 7 days', count: c.week },
    { key: 'notready', level: 'bad', label: 'Not ready', count: c.notReady },
    section('acme', data.acme.state === 'read', 'ACME failing', c.acmeFailing, 'ACME not read'),
    section('issuers', data.issuers.state === 'read', 'Issuers broken', c.issuersBroken, 'Issuers not read'),
    { key: 'month', level: 'warn', label: '< 30 days', count: c.month },
    { key: 'overdue', level: 'warn', label: 'Renewal late', count: c.renewalOverdue },
  ];
}

export const calm = (data: Overview): string | undefined => (parts(data).every((p) => p.count === 0) ? 'ready' : undefined);

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getOverview(cluster, '', signal));

export const stateOf = (data: Overview): ExtensionState =>
  data.installed
    ? summaryOf({
        // After a number, "< 30 days" would read as a sum.
        parts: parts(data).map((p) => ({ ...p, label: p.label.replace(/^< /, 'expiring within ') })),
        total: data.counts.total,
        floor: !data.complete,
        noun: 'certificates',
        one: 'certificate',
        calm: calm(data),
      })
    : { level: 'off', text: 'Not installed' };
