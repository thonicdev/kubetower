import { summaryOf, type ExtensionState, type ListPart } from '@kubetower/ui';

import { fillKnown, getOverview, type Overview } from './data';

/** What is not calm, each a filter. What was not read is said as such, never counted as none. */
export function parts(data: Overview): ListPart[] {
  const c = data.counts;
  return [
    { key: 'lost', level: 'bad', label: 'Lost', count: c.lost },
    { key: 'pending', level: 'warn', label: 'Pending', count: c.pending },
    // No claim measured: how many are full is unknown, never 0, and "Unread" says so. Some unread: those may be full too.
    fillKnown(data)
      ? { key: 'full', level: c.bad > 0 ? 'bad' : 'warn', label: c.unread > 0 ? '≥ 80 %, some not read' : '≥ 80 %', count: c.warn + c.bad }
      : { key: 'full', level: 'unknown', label: 'Fill not read', count: 0, all: true },
    { key: 'orphans', level: 'warn', label: 'Orphans', count: c.orphans },
    { key: 'unmeasured', level: 'warn', label: 'Unread', count: c.unread },
    data.snapshots.state === 'read'
      ? { key: 'unsnapshotted', level: 'off', label: 'No snapshot', count: c.claims - c.snapshotted }
      : { key: 'unsnapshotted', level: 'unknown', label: 'Snapshots not read', count: data.snapshots.state === 'absent' ? 0 : 1, all: true },
  ];
}

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getOverview(cluster, '', signal, true));

export function stateOf(data: Overview): ExtensionState {
  // With no claim measured, one may be full: that is not fine.
  const blind = data.counts.claims > 0 && !fillKnown(data);
  return summaryOf({
    // After a number, "≥ 80 %" would read as one more.
    parts: parts(data).map((p) => (p.key !== 'full' ? p : blind ? { ...p, count: 1 } : { ...p, label: p.label.replace('≥ 80 %', 'at 80 % or more') })),
    total: data.counts.claims,
    floor: !data.complete,
    noun: 'claims',
    one: 'claim',
    unread: data.volumesRead.state !== 'read' ? 'Volumes not read' : data.classesRead.state !== 'read' ? 'Classes not read' : undefined,
  });
}
