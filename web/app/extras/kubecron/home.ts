import { summaryOf, type ExtensionState } from '@kubetower/ui';

import { getBoard, type Board, type BoardAnswer } from './data';
import { collectorIsMissed } from './InstallCollector';

export const home = async (cluster: string, signal: AbortSignal): Promise<ExtensionState> => stateOf(await getBoard(cluster, signal));

/** What the page could not judge the runs by. A cluster with no collector has none to read. */
const unread = ({ collector, history, retained }: Board): string | undefined =>
  collectorIsMissed(collector) || (collector.state === 'ok' && !history.ok) ? 'History not read' : retained.ok ? undefined : 'Runs not read';

/** A run in flight is what a CronJob is for, and one that is suspended was stopped on purpose. */
export function stateOf({ board, list }: BoardAnswer): ExtensionState {
  const rows = list.state === 'ok' ? list.items : [];
  const count = (of: (row: (typeof rows)[number]) => boolean): number => rows.filter(of).length;
  return summaryOf({
    parts: [
      { key: 'missed', level: 'bad', label: 'Missed', count: count((r) => r.verdict === 'missed') },
      { key: 'failing', level: 'bad', label: 'Failing', count: count((r) => r.history !== undefined && (r.history.failing === true || (r.history.runs > 0 && r.history.failed === r.history.runs))) },
      { key: 'overlapping', level: 'warn', label: 'Overlapping', count: count((r) => r.activeCount > 1) },
      { key: 'unknown', level: 'unknown', label: 'Cannot say', count: count((r) => r.verdict === 'unknown') },
    ],
    total: rows.length,
    floor: !board.complete,
    noun: 'CronJobs',
    one: 'CronJob',
    unread: rows.length === 0 ? undefined : unread(board),
    calm: rows.every((r) => r.verdict === 'ok') ? 'on time' : undefined,
  });
}
