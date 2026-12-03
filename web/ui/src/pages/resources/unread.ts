import type { Cell, ListPage } from '../../api';

/**
 * A cell the list read stopped before - a custom column past the read's time
 * budget: `unreadable`, with the reason `timeout`. Not a field the object
 * lacks, which is the bare em dash: an answer cut short is not an empty one.
 */
export function isUnread(cell: Cell | undefined): boolean {
  return cell?.state === 'unreadable' && cell.reason?.code === 'timeout';
}

/**
 * How many of the page's rows hold an unread cell in a column drawn, and the
 * server's reason. A hidden column is still read, and its unread cells would
 * make the list say partial with no hourglass on screen.
 */
export function unreadRows(page: ListPage | undefined): { count: number; why: string } {
  const shown = (page?.columns ?? []).filter((column) => column.visible).map((column) => column.key);
  let count = 0;
  let why = '';
  for (const row of page?.rows ?? []) {
    const found = shown.map((key) => row.cells[key]).find(isUnread);
    if (found === undefined) continue;
    count += 1;
    if (why === '') why = found.reason?.message ?? '';
  }
  return { count, why };
}
