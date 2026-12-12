import type { ExtensionCell } from '@kubetower/ui';

import { ago, before, getColumn, sinceFirstSeen, type ColumnAnswer, type ColumnEntry } from './data';
import { changeLabel } from './model';

type Cells = Readonly<Record<string, ExtensionCell>>;

/** "rollout web rev. 7, 20 min ago": the latest change, or nothing. */
function changeOf(entry: ColumnEntry, generatedAt: string): string | undefined {
  const c = entry.lastChange;
  if (c === null) return undefined;
  const when = ago(c.time, generatedAt);
  return `${changeLabel(c)}, ${when === 'now' ? 'just now' : `${when} ago`}`;
}

/** The count's text: `12`, `12+` when some were cut, `?` when the Events were not readable. */
export function countOf(entry: ColumnEntry): string {
  if (entry.state === 'unreadable') return '?';
  return entry.state === 'partial' ? `${String(entry.warnings)}+` : String(entry.warnings);
}

/** "3 Warnings, 1 h · rollout web rev. 7, 20 min ago": the count, and the latest change on hover;
 *  "since first seen 2 h ago" in place of "1 h" when a Warning counted began repeating before the hour. */
export function hintOf(entry: ColumnEntry, generatedAt: string): string {
  const span = entry.firstSeenAgeSeconds === undefined ? '1 h' : sinceFirstSeen(before(generatedAt, entry.firstSeenAgeSeconds), generatedAt);
  const count =
    entry.state === 'unreadable'
      ? 'Events not readable here'
      : `${countOf(entry)} Warning${entry.warnings === 1 && entry.state !== 'partial' ? '' : 's'}, ${span}${entry.state === 'partial' ? ', read cut short' : ''}`;
  const change = changeOf(entry, generatedAt);
  const changes = entry.changesPartial === true ? [change ?? 'changes', 'not all read'].join(', ') : change;
  return changes === undefined ? count : `${count} · ${changes}`;
}

/** One cell per object the answer names: its Warnings of the hour, amber above none;
 *  never a 0 where the Events were not read in full. */
export function cellsFrom(answer: ColumnAnswer): Cells {
  const out: Record<string, ExtensionCell> = {};
  for (const [key, entry] of Object.entries(answer.objects)) {
    out[key] = {
      text: countOf(entry),
      hint: hintOf(entry, answer.generatedAt),
      ...(entry.state !== 'unreadable' && entry.warnings > 0 ? { tone: 'warn' } : {}),
    };
  }
  return out;
}

/** The Events column of a list: one read for the whole list, none per row. */
export async function eventsCells(list: { cluster: string; kind: string }, signal: AbortSignal): Promise<Cells> {
  return cellsFrom(await getColumn(list.cluster, list.kind, signal));
}
