import type { Row } from '../../api';

/**
 * Ordering the rows, on the client, by `Cell.sort`.
 *
 * ## Why the client
 *
 * `GET /api/c/{cluster}/r/{kind}` takes a namespace, a selector and a search
 * term, and **no sort parameter**. That is not an omission: the payload carries
 * `Cell.sort` beside `Cell.text` precisely *"so that a size column sorts by
 * bytes rather than by the string 9 MiB"*, which is a fact the server sends in
 * order that the client can order rows with it. There is no pagination on the
 * endpoint either, so the client holds the whole list and ordering it locally is
 * ordering all of it — the one condition under which a client-side sort is not a
 * lie.
 *
 * The order is therefore **not in the address bar** and a bookmark does not
 * carry it. Putting it in the URL is not done because the address is the record of *the request*, and a sort that
 * appears there while no request carries it invites the next reader to add a
 * parameter the server does not read.
 *
 * ## An absence is not a small value
 *
 * A row with nothing in the sorted column goes **last in both directions**.
 * Treating a missing value as zero or as the empty string puts every unmeasured
 * node at the top of an ascending sort by CPU, which reads as a row of idle
 * machines and is the one misreading this whole product is organized against.
 */

export type Direction = 'asc' | 'desc';

/** What a cell sorts by: the server's key where it sent one, the drawn text
 *  otherwise. `null` is *no value*, which is not the same as an empty string. */
function keyOf(row: Row, column: string): string | number | null {
  const cell = row.cells[column];
  if (cell === undefined) return null;
  if (cell.sort !== undefined && cell.sort !== null) return cell.sort;
  // A cell that is not `ok` has no value to sort by, whatever its text says.
  if (cell.state !== undefined && cell.state !== 'ok' && cell.state !== 'empty') return null;
  if (cell.reading !== undefined && cell.reading.value === null) return null;
  return cell.text === '' ? null : cell.text;
}

/**
 * A cell's first address as numbers that compare in address order: the family
 * (4 before 6), then every byte, then a prefix length where one is written
 * (`10.0.0.0/24`). A dual-stack cell (`10.0.0.9, fd00::9`) sorts by its first.
 * `null` when the text does not start with an address.
 */
export function addressKey(text: string): number[] | null {
  const first = text.trim().split(/[\s,]+/, 1)[0] ?? '';
  const slash = first.indexOf('/');
  const host = (slash < 0 ? first : first.slice(0, slash)).replace(/%.*$/, '');
  let prefix: number[] = [];
  if (slash >= 0) {
    const bits = first.slice(slash + 1);
    if (!/^\d{1,3}$/.test(bits)) return null;
    prefix = [Number(bits)];
  }
  const v4 = ipv4Bytes(host);
  if (v4) return [4, ...v4, ...prefix];
  const v6 = ipv6Bytes(host);
  if (v6) return [6, ...v6, ...prefix];
  return null;
}

function ipv4Bytes(text: string): number[] | null {
  const parts = text.split('.');
  if (parts.length !== 4) return null;
  const bytes = parts.map((p) => (/^\d{1,3}$/.test(p) ? Number(p) : NaN));
  return bytes.every((b) => b <= 255) ? bytes : null;
}

function ipv6Bytes(text: string): number[] | null {
  if (!text.includes(':')) return null;
  const halves = text.split('::');
  if (halves.length > 2) return null;
  const groups = (half: string): number[] | null => {
    if (half === '') return [];
    const out: number[] = [];
    const parts = half.split(':');
    for (let i = 0; i < parts.length; i++) {
      const part = parts[i] ?? '';
      // An IPv4 tail (`::ffff:10.0.0.1`) is the last 32 bits.
      if (i === parts.length - 1 && part.includes('.')) {
        const v4 = ipv4Bytes(part);
        if (!v4) return null;
        out.push(v4[0]! * 256 + v4[1]!, v4[2]! * 256 + v4[3]!);
        continue;
      }
      if (!/^[0-9a-fA-F]{1,4}$/.test(part)) return null;
      out.push(parseInt(part, 16));
    }
    return out;
  };
  const head = groups(halves[0] ?? '');
  const tail = halves.length === 2 ? groups(halves[1] ?? '') : [];
  if (!head || !tail) return null;
  const missing = 8 - head.length - tail.length;
  if (halves.length === 2 ? missing < 1 : missing !== 0) return null;
  const all = [...head, ...new Array<number>(missing).fill(0), ...tail];
  return all.flatMap((g) => [g >> 8, g & 0xff]);
}

function compareAddresses(a: number[], b: number[]): number {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const d = (a[i] ?? 0) - (b[i] ?? 0);
    if (d !== 0) return d;
  }
  return a.length - b.length;
}

function compareKeys(a: string | number, b: string | number): number {
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  // Addresses by address: a digit run read as decimal and a letter as text put
  // `::10` before `::a`. An address goes before what is not one (a host name,
  // `<pending>`), so the order stays one order on a mixed column.
  const addrA = typeof a === 'string' ? addressKey(a) : null;
  const addrB = typeof b === 'string' ? addressKey(b) : null;
  if (addrA && addrB) return compareAddresses(addrA, addrB);
  if (addrA) return -1;
  if (addrB) return 1;
  // `numeric` so `pod-2` precedes `pod-10`, which is what an operator reading a
  // list of replicas means by alphabetical.
  return String(a).localeCompare(String(b), undefined, { numeric: true, sensitivity: 'base' });
}

export function orderRows(
  rows: readonly Row[],
  column: string,
  direction: Direction,
): readonly Row[] {
  const sign = direction === 'asc' ? 1 : -1;
  // A copy: `sort` mutates, and the array in the cache is the answer the server
  // gave. Sorting it in place would reorder the cached page and make the next
  // render's "unsorted" order depend on what was last clicked.
  return [...rows].sort((left, right) => {
    const a = keyOf(left, column);
    const b = keyOf(right, column);
    if (a === null && b === null) return 0;
    if (a === null) return 1;
    if (b === null) return -1;
    return sign * compareKeys(a, b);
  });
}
