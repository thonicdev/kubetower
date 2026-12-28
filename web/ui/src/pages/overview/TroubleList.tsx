import type { ReactNode } from 'react';

import type { Ref } from '../../api';
import { formatInstant } from '../../components/instant';
import { bodyCell } from '../../components/tableLook';
import { LINE_CELL, LINE_ROW, PanelTable, ToneDot } from './Bits';
import type { TroubleEntry } from './data';
import { Paged } from './Paged';
import { RefLink } from './RefLink';

/** Rows one of the two attention lists shows at once: the worst first, and the
 *  rest a page away. */
export const ATTENTION_ROWS = 10;

/** The horizontal padding of every cell of the page's lists. */
export const PAD = 'px-1.5 md:first:pl-3 md:last:pr-3';

/** On a phone the namespace is a line of its own, a link; from `md` up it is
 *  the gray words after the name. */
export const PHONE_ONLY = 'md:hidden';

/** The namespace an object is in, or nothing for one that is in none: the
 *  server sends its own dash for those. */
export function placed(scope: Ref | undefined): Ref | undefined {
  return scope === undefined || scope.text === '—' ? undefined : scope;
}

/** A name, then its namespace in gray. Where both are too long each gives way in
 *  proportion: a namespace cut to a letter tells no two objects apart. */
export function Named({ reference, scope, title, mark }: { reference: Ref; scope: Ref | undefined; title: string; mark?: ReactNode }): ReactNode {
  const inside = placed(scope);
  return (
    <span className="flex min-w-0 items-baseline gap-1.5">
      <span className="min-w-0">
        <RefLink reference={reference} title={title} fill />
      </span>
      {mark}
      {inside === undefined ? null : (
        <span className="min-w-0 text-xs text-muted max-md:hidden">
          <RefLink reference={inside} fill quiet />
        </span>
      )}
    </span>
  );
}

export function nameTitle(scope: Ref | undefined, name: string, kind?: string): string {
  const inside = placed(scope);
  const whole = inside === undefined ? name : `${inside.text}/${name}`;
  return kind === undefined ? whole : `${kind} ${whole}`;
}

function TroubleRow({ row }: { row: TroubleEntry }): ReactNode {
  return (
    <tr className={`${LINE_ROW} max-md:grid-cols-[auto_auto_minmax(0,1fr)_auto]`}>
      <td className={`${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="flex items-center">
          <ToneDot tone={row.tone} />
          <span className="sr-only">{row.kind?.text ?? '—'}</span>
        </span>
      </td>
      <td className={`${PHONE_ONLY} ${LINE_CELL} max-md:col-start-2 max-md:row-start-2 max-md:self-start max-md:text-xs ${bodyCell(false, PAD)}`}>
        {row.scope === undefined ? (
          '—'
        ) : (
          <span className="block max-w-36 max-md:max-w-24">
            <RefLink reference={row.scope} fill />
          </span>
        )}
      </td>
      <td className={`${LINE_CELL} max-md:col-span-2 max-md:col-start-2 max-md:row-start-1 ${bodyCell(false, PAD)}`}>
        <span className="block md:w-52 md:@2xl:w-72 md:@5xl:w-96">
          <Named reference={row.object} scope={row.scope} title={nameTitle(row.scope, row.object.text, row.kind?.text)} />
        </span>
      </td>
      {/* What takes what the other columns leave, on one line, and is whole on
          hover. A phone has no hover, so there it wraps. */}
      <td className={`w-full max-w-0 max-md:col-span-2 max-md:col-start-3 max-md:row-start-2 max-md:max-w-none max-md:text-xs ${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="block md:truncate max-md:whitespace-normal max-md:wrap-anywhere" title={row.detail}>
          {row.detail}
        </span>
      </td>
      {/* The server's own age, and the instant on hover. A kind that keeps no
          record of it draws the dash and says why: never "0s". */}
      <td
        className={`${LINE_CELL} text-right max-md:col-start-4 max-md:row-start-1 ${bodyCell(false, PAD)} whitespace-nowrap text-muted tabular-nums`}
        title={
          row.since === undefined
            ? 'this kind keeps no record of when it left the state it declares'
            : formatInstant(row.since, { year: true, seconds: true })
        }
      >
        {row.age ?? '—'}
      </td>
    </tr>
  );
}

/**
 * What is not in the state it declares: worst first, ten lines at a time. The
 * page around it draws the title, the total and what could not be read.
 */
export function TroubleList({ rows }: { rows: readonly TroubleEntry[] }): ReactNode {
  return (
    <Paged items={rows} size={ATTENTION_ROWS} what="Workloads not in the state they declare">
      {(shown) => (
        <PanelTable
          label="Workloads not in the state they declare"
          stacks
          pad={PAD}
          head={[
            { key: 'kind', text: 'Kind' },
            { key: 'namespace', text: 'Namespace', className: PHONE_ONLY },
            { key: 'name', text: 'Name' },
            { key: 'what', text: 'What' },
            { key: 'since', text: 'Since' },
          ]}
        >
          {shown.map((row, index) => (
            <TroubleRow key={`${row.object.text}:${String(index)}`} row={row} />
          ))}
        </PanelTable>
      )}
    </Paged>
  );
}
