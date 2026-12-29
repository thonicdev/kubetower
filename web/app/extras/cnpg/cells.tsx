import { useRef, type ReactNode } from 'react';
import { CloseButton, CopyButton, Pill } from '@kubetower/ui';

import type { Cell, Rows } from './data';
import { bytes } from './parts';

// How a value of a table, or of a statement's result, is drawn: in its cell,
// for its type, and in full once picked.

export function cellLook(type: string | undefined, on: boolean): string {
  return `max-w-72 cursor-pointer truncate ${numeric(type) ? 'text-right tabular-nums' : ''} ${on ? 'bg-accent/15' : ''}`;
}

/** Where the pages stop short: a page cut at 4 MiB, or no next page although
 *  the table goes on (a view past 10,000 rows, a key too long to page on). */
export function Reach({ rows: r }: { rows: Rows }): ReactNode {
  if (r.bounded === true) {
    return (
      <Pill tone="warn" title="This page stopped at 4 MiB; the next goes on from its last row">
        4 MiB
      </Pill>
    );
  }
  if (!r.more || r.next !== undefined) return null;
  return r.key === 'offset' ? (
    <Pill tone="warn" title="Pages by offset go up to 10,000 rows">
      10,000 max
    </Pill>
  ) : (
    <Pill tone="warn" title="The key is too long to page on">
      last page
    </Pill>
  );
}

export function range(r: Rows): string {
  if (r.rows.length === 0) return '0 rows';
  const start = (r.start ?? 0) + 1;
  return `${start.toLocaleString('en-US')}–${(start + r.rows.length - 1).toLocaleString('en-US')}`;
}

const NUMERIC = /^(smallint|integer|bigint|numeric|real|double precision|decimal|money|int[248]?|float[48]?)(\(.*\))?$/;
export function numeric(type: string | undefined): boolean {
  return type !== undefined && NUMERIC.test(type);
}

function isJson(type: string): boolean {
  return type === 'json' || type === 'jsonb';
}

/** One value in its cell, for its type. */
export function CellValue({ value, type }: { value: Cell; type: string }): ReactNode {
  if (value.null === true) return <span className="text-muted italic">null</span>;
  if (value.bytes !== undefined) {
    return (
      <span className="font-mono">
        <span className="text-muted">{bytes(value.bytes)}</span> {value.hex ?? ''}
      </span>
    );
  }
  const text = value.text ?? '';
  if (type === 'boolean') return <span className="font-mono">{text === 't' || text === 'true' ? 'true' : 'false'}</span>;
  return (
    <span className="font-mono">
      {isJson(type) ? oneLine(text) : text}
      {value.cut === true ? '…' : ''}
    </span>
  );
}

function oneLine(text: string): string {
  return text.replace(/\s+/g, ' ');
}

/** The value a cell holds in full: JSON laid out, a bytea's first bytes, a
 *  long text whole as far as it was read. */
export function CellDetail({ column, value, onClose }: { column: { name: string; type: string } | undefined; value: Cell | undefined; onClose: () => void }): ReactNode {
  const block = useRef<HTMLSpanElement>(null);
  if (column === undefined || value === undefined) return null;
  const text = value.text ?? '';
  let shown = text;
  if (isJson(column.type) && value.cut !== true) {
    try {
      shown = JSON.stringify(JSON.parse(text), null, 2);
    } catch {
      shown = text;
    }
  }
  return (
    <aside className="flex flex-col gap-2 rounded-md border border-line bg-panel-2 p-2 text-xs" data-cell-detail="" aria-label={column.name}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono font-medium">{column.name}</span>
        <Pill neutral="muted">{column.type}</Pill>
        {value.cut === true ? <Pill tone="warn" title="Read up to 512 characters">cut</Pill> : null}
        {value.bytes !== undefined ? <Pill neutral="muted">{bytes(value.bytes)}</Pill> : null}
        <span className="ml-auto flex items-center gap-1">
          {value.null === true || value.bytes !== undefined ? null : (
            // Keyed on the value, as the callers key this on the cell: what is said of one is not left on the next.
            <CopyButton key={text} value={text} label="Copy" selectRef={block} />
          )}
          <CloseButton onClick={onClose} label="Close the value" />
        </span>
      </div>
      {value.null === true ? (
        <span className="text-muted italic">null</span>
      ) : value.bytes !== undefined ? (
        <pre className="font-mono break-all whitespace-pre-wrap">{value.hex ?? ''}</pre>
      ) : (
        <pre className="max-h-64 overflow-auto font-mono break-words whitespace-pre-wrap">
          <span ref={block}>{shown}</span>
          {value.cut === true ? '…' : ''}
        </pre>
      )}
    </aside>
  );
}

