import type { ExtensionCell } from '@kubetower/ui';

import { ago, getColumn, type ColumnAnswer, type ColumnEntry } from './data';
import { changeLabel } from './model';

type Cells = Readonly<Record<string, ExtensionCell>>;

/** "3 Warnings, 1 h · rollout web rev. 7, 20 min ago": the count, and the latest change on hover. */
export function hintOf(entry: ColumnEntry, generatedAt: string): string {
  const count = `${String(entry.warnings)} Warning${entry.warnings === 1 ? '' : 's'}, 1 h`;
  const c = entry.lastChange;
  if (c === null) return count;
  const when = ago(c.time, generatedAt);
  return `${count} · ${changeLabel(c)}, ${when === 'now' ? 'just now' : `${when} ago`}`;
}

/** One cell per object the answer names: its Warnings of the hour, amber above none. */
export function cellsFrom(answer: ColumnAnswer): Cells {
  const out: Record<string, ExtensionCell> = {};
  for (const [key, entry] of Object.entries(answer.objects)) {
    out[key] = {
      text: String(entry.warnings),
      hint: hintOf(entry, answer.generatedAt),
      ...(entry.warnings > 0 ? { tone: 'warn' } : {}),
    };
  }
  return out;
}

/** The Events column of a list: one read for the whole list, none per row. */
export async function eventsCells(list: { cluster: string; kind: string }, signal: AbortSignal): Promise<Cells> {
  return cellsFrom(await getColumn(list.cluster, list.kind, signal));
}
