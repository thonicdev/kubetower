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

/** The kind and the namespace of a list that has the page to itself: columns of
 *  their own where it is wide enough for them. */
const WIDE_ONLY = 'hidden @4xl:table-cell';

/** The namespace an object is in, or nothing for one that is in none: the
 *  server sends its own dash for those. */
export function placed(scope: Ref | undefined): Ref | undefined {
  return scope === undefined || scope.text === '—' ? undefined : scope;
}

/** A name, then its namespace in gray. Where both are too long each gives way in
 *  proportion: a namespace cut to a letter tells no two objects apart. */
export function Named({
  reference,
  scope,
  title,
  mark,
  columns = false,
  broken = false,
}: {
  reference: Ref;
  scope: Ref | undefined;
  title: string;
  mark?: ReactNode;
  /** The namespace has a column of its own where the list is wide. */
  columns?: boolean;
  /** On a phone the name is whole, on as many lines as it needs. */
  broken?: boolean;
}): ReactNode {
  const inside = placed(scope);
  return (
    <span className="flex min-w-0 items-baseline gap-1.5">
      <span className="min-w-0">
        <RefLink reference={reference} title={title} fill broken={broken} />
      </span>
      {mark}
      {inside === undefined ? null : (
        <span className={`min-w-0 text-xs text-muted max-md:hidden ${columns ? '@4xl:hidden' : ''}`}>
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

/** The longest kind a 32 wide column holds whole. */
const SHORT_KIND = 'ClusterRoleBinding'.length;

/** The longest name the narrowest phone holds on a line. */
const SHORT_NAME = 22;

function TroubleRow({
  row,
  columns,
  longKinds,
  dated,
  spaced,
}: {
  row: TroubleEntry;
  columns: boolean;
  longKinds: boolean;
  dated: boolean;
  spaced: boolean;
}): ReactNode {
  const inside = placed(row.scope);
  // A name made of a domain has places to break at, and its end says which it is.
  const broken = columns && row.object.text.length > SHORT_NAME && row.object.text.includes('.');
  return (
    <tr className={`${LINE_ROW} max-md:grid-cols-[auto_auto_minmax(0,1fr)_auto]`}>
      <td className={`${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className="flex items-center">
          <ToneDot tone={row.tone} />
          <span className={`sr-only ${columns ? '@4xl:hidden' : ''}`}>{row.kind?.text ?? '—'}</span>
        </span>
      </td>
      {inside === undefined ? (
        // Heard and not drawn: the line starts with what is wrong.
        <td className={`${PHONE_ONLY} ${bodyCell(false, PAD)} max-md:sr-only`}>—</td>
      ) : (
        <td className={`${PHONE_ONLY} ${LINE_CELL} max-md:col-start-2 max-md:row-start-2 max-md:self-start max-md:text-xs ${bodyCell(false, PAD)}`}>
          <span className="block max-w-36 max-md:max-w-24">
            <RefLink reference={inside} fill />
          </span>
        </td>
      )}
      <td className={`${LINE_CELL} ${dated ? 'max-md:col-span-2' : 'max-md:col-span-3'} max-md:col-start-2 max-md:row-start-1 ${bodyCell(false, PAD)}`}>
        <span className={columns && !broken ? 'block max-md:flex max-md:h-5 max-md:flex-wrap max-md:gap-x-2 max-md:overflow-hidden md:w-52 md:@2xl:w-72' : columns ? 'block md:w-52 md:@2xl:w-72' : 'block md:w-52 md:@2xl:w-72 md:@5xl:w-96'}>
          <Named reference={row.object} scope={row.scope} title={nameTitle(row.scope, row.object.text, row.kind?.text)} columns={columns} broken={broken} />
          {/* On a phone after the name where the line has room for it whole:
              one that has none wraps, out of the line. */}
          {columns && !broken ? (
            <span className="text-xs/5 text-muted md:hidden" aria-hidden data-kind-word="">
              {row.kind?.text}
            </span>
          ) : null}
        </span>
      </td>
      {columns ? (
        <>
          <td className={`${WIDE_ONLY} ${bodyCell(false, PAD)} text-muted`}>
            <span className={`block truncate ${longKinds ? 'w-44' : 'w-32'}`} title={row.kind?.text} data-kind-column="">
              {row.kind?.text ?? '—'}
            </span>
          </td>
          {spaced ? (
            <td className={`${WIDE_ONLY} ${bodyCell(false, PAD)}`}>
              <span className="block w-32">{inside === undefined ? '—' : <RefLink reference={inside} fill quiet />}</span>
            </td>
          ) : null}
        </>
      ) : null}
      {/* What takes what the other columns leave, on one line, and is whole on
          hover. A phone has no hover, so there it wraps. */}
      <td className={`w-full max-w-0 ${inside === undefined ? 'max-md:col-span-3 max-md:col-start-2' : 'max-md:col-span-2 max-md:col-start-3'} max-md:row-start-2 max-md:max-w-none max-md:text-xs ${LINE_CELL} ${bodyCell(false, PAD)}`}>
        <span className={`block md:truncate max-md:whitespace-normal max-md:wrap-anywhere ${row.tone === 'muted' ? 'text-muted' : ''}`} title={row.detail} data-why="">
          {row.detail}
        </span>
      </td>
      {/* The server's own age, and the instant on hover. A kind that keeps no
          record of it draws the dash and says why: never "0s". */}
      {dated ? (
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
      ) : null}
    </tr>
  );
}

/**
 * What is not in the state it declares: worst first, ten lines at a time. The
 * page around it draws the title, the total and what could not be read.
 *
 * `columns` is for a page the list has to itself: the kind and the namespace have
 * a column each, where it is wide enough.
 */
export function TroubleList({
  rows,
  columns = false,
  label = 'Workloads not in the state they declare',
}: {
  rows: readonly TroubleEntry[];
  columns?: boolean;
  /** What the rows are, for who hears the table and does not see its title. */
  label?: string;
}): ReactNode {
  const longKinds = rows.some((row) => (row.kind?.text.length ?? 0) > SHORT_KIND);
  // Of the whole list and not of the page shown: a column does not come and go.
  const dated = rows.some((row) => row.age !== undefined);
  const spaced = rows.some((row) => placed(row.scope) !== undefined);
  return (
    <Paged items={rows} size={ATTENTION_ROWS} what={label}>
      {(shown) => (
        <PanelTable
          label={label}
          stacks
          pad={PAD}
          head={[
            { key: 'kind', text: columns ? 'State' : 'Kind' },
            { key: 'namespace', text: 'Namespace', className: PHONE_ONLY },
            { key: 'name', text: 'Name' },
            ...(columns
              ? [
                  { key: 'kind-column', text: 'Kind', className: WIDE_ONLY },
                  ...(spaced ? [{ key: 'namespace-column', text: 'Namespace', className: WIDE_ONLY }] : []),
                ]
              : []),
            { key: 'what', text: 'What' },
            ...(dated ? [{ key: 'since', text: 'Since' }] : []),
          ]}
        >
          {shown.map((row, index) => (
            <TroubleRow key={`${row.object.text}:${String(index)}`} row={row} columns={columns} longKinds={longKinds} dated={dated} spaced={spaced} />
          ))}
        </PanelTable>
      )}
    </Paged>
  );
}
