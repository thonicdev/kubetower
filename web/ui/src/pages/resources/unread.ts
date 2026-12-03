import type { Cell, ListPage } from '../../api';

/**
 * A cell the list read stopped before - a custom column past the read's time
 * budget: `unreadable`, with the reason `timeout`. Not a field the object
 * lacks, which is the bare em dash: an answer cut short is not an empty one.
 */
export function isUnread(cell: Cell | undefined): boolean {
  return cell?.state === 'unreadable' && cell.reason?.code === 'timeout';
}

/** How many of the page's rows hold an unread cell, and the server's reason. */
export function unreadRows(page: ListPage | undefined): { count: number; why: string } {
  let count = 0;
  let why = '';
  for (const row of page?.rows ?? []) {
    const found = Object.values(row.cells).find(isUnread);
    if (found === undefined) continue;
    count += 1;
    if (why === '') why = found.reason?.message ?? '';
  }
  return { count, why };
}
