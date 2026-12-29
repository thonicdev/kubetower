import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { CloseButton, Dialog, applePlatform, pageTitle, useCapabilities, HEAD_ROW, KeyLayer, Pending, Pill, ROW, TABLE, bodyCell, btnPrimary, btnSecondary, focusRing, headCell } from '@kubetower/ui';

import { CellDetail, CellValue, Reach, cellLook, range } from './cells';
import { CnpgProblem, SQL_OFF, checkStatement, getRows, runStatement, tableHref, type Cell, type Column, type Filter, type FilterOp, type Sort, type StatementAnswer } from './data';
import { Problem } from './states';

interface At {
  cluster: string;
  namespace: string;
  name: string;
  database: string;
  schema: string;
  table: string;
}

/**
 * A table, over the page or in a page of its own: its rows filtered and
 * sorted on the server a page at a time, read as the database's owner only
 * (`extras/cnpg/filter.go`, `owner.go`).
 */
export function TableWindow({ onClose, ...at }: At & { onClose: () => void }): ReactNode {
  const href = tableHref(at.cluster, at.namespace, at.name, at);
  // The desktop's native window has no tab to open the page in (#460): ⧉ is
  // drawn once the capabilities say this is not it, never while they load.
  const capabilities = useCapabilities().data;
  const offerTab = capabilities !== undefined && capabilities.nativeWindow !== true;
  return (
    <Dialog title={`${at.name} · ${at.database} · ${at.schema}.${at.table}`} onClose={onClose} size="viewport" layer={KeyLayer.Overlay}>
      <div
        className="flex h-[60vh] w-full min-h-0 flex-col max-sm:h-full" // style-allow: the window's height, under the page's
        data-table-window={`${at.schema}.${at.table}`}
      >
        <Workspace
          key={tableKey(at)}
          at={at}
          extra={
            !offerTab ? undefined : (
              <a href={href} target="_blank" rel="noopener" className={`${btnSecondary} ml-auto`} data-new-window="" title="New window" aria-label="New window">
                <span aria-hidden="true">⧉</span>
              </a>
            )
          }
        />
      </div>
    </Dialog>
  );
}

/** The table in a page of its own: the address names the database, the schema and the table. */
export function TablePage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  const [search] = useSearchParams();
  const at: At = { cluster, namespace, name, database: search.get('db') ?? '', schema: search.get('schema') ?? '', table: search.get('table') ?? '' };
  useEffect(() => {
    document.title = `${at.schema}.${at.table} · ${at.name} · KubeTower`;
  }, [at.schema, at.table, at.name]);
  return (
    <main className="flex h-full min-h-0 flex-col gap-2 p-4 max-sm:p-2" data-table-page={`${at.schema}.${at.table}`}>
      <div className="flex flex-wrap items-baseline gap-2">
        <h1 className={`${pageTitle} font-mono`}>
          {at.schema === 'public' ? null : <span className="text-muted">{at.schema}.</span>}
          {at.table}
        </h1>
        <span className="text-xs text-muted" title={`${cluster} · ${namespace}`}>
          {name}
        </span>
        <span className="font-mono text-xs text-muted">{at.database}</span>
      </div>
      <div
        className="flex h-[calc(100vh-8rem)] min-h-0 flex-col" // style-allow: the viewport less the page's header and padding
      >
        <Workspace key={tableKey(at)} at={at} />
      </div>
    </main>
  );
}

/** One table's identity: the workspace is keyed on it, so another table,
 *  even through an address changed in place, starts with its own prefill and
 *  no filter, sort or statement of the previous one. */
function tableKey(at: At): string {
  return JSON.stringify([at.cluster, at.namespace, at.name, at.database, at.schema, at.table]);
}

type View = 'rows' | 'sql';
const VIEWS: readonly { key: View; label: string }[] = [
  { key: 'rows', label: 'Rows' },
  { key: 'sql', label: 'SQL' },
];

/** The rows or one statement, and how they were read. */
function Workspace({ at, extra }: { at: At; extra?: ReactNode }): ReactNode {
  const { cluster, namespace, name, database, schema, table } = at;
  const [view, setView] = useState<View>('rows');
  // Each tab stays mounted once opened, hidden when the other shows: a
  // typed statement and its answer, and the rows' filters, sort and page,
  // are where they were left. SQL mounts on its first opening only.
  const [sqlOpened, setSqlOpened] = useState(false);
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <div role="tablist" aria-label="Table views" className="flex gap-1">
          {VIEWS.map((v) => (
            <button
              key={v.key}
              type="button"
              role="tab"
              aria-selected={view === v.key}
              data-table-view={v.key}
              onClick={() => {
                setView(v.key);
                if (v.key === 'sql') setSqlOpened(true);
              }}
              className={`-mb-px border-b-2 px-2.5 py-1 text-sm ${view === v.key ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg'} ${focusRing}`}
            >
              {v.label}
            </button>
          ))}
        </div>
        <Pill tone="info">read-only</Pill>
        <Pill tone="warn" title="Beta: tell us what you think">Beta</Pill>
        {extra}
      </div>
      <div role="tabpanel" data-table-panel="rows" className={view === 'rows' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}>
        <RowsView cluster={cluster} namespace={namespace} name={name} database={database} schema={schema} table={table} />
      </div>
      {sqlOpened ? (
        <div role="tabpanel" data-table-panel="sql" className={view === 'sql' ? 'flex min-h-0 flex-1 flex-col' : 'hidden'}>
          <SqlView cluster={cluster} namespace={namespace} name={name} database={database} schema={schema} table={table} />
        </div>
      ) : null}
    </div>
  );
}

/** Postgres' reserved and type or function name keywords, which a bare
 *  name may not be, and the words the statement route reads for the shape
 *  of a statement (WITH, CASE, END, BETWEEN, a window frame's). */
const KEYWORDS: ReadonlySet<string> = new Set(
  (
    'all analyse analyze and any array as asc asymmetric both case cast check collate column constraint create ' +
    'current_catalog current_date current_role current_time current_timestamp current_user default deferrable desc ' +
    'distinct do else end except false fetch for foreign from grant group having in initially intersect into lateral ' +
    'leading limit localtime localtimestamp not null offset on only or order placing primary references returning ' +
    'select session_user some symmetric system_user table then to trailing true union unique user using variadic when ' +
    'where window with ' +
    'authorization binary collation concurrently cross current_schema freeze full ilike inner is isnull join left like ' +
    'natural notnull outer overlaps right similar tablesample verbose ' +
    'between exists row rows range groups values interval preceding following current escape zone operator'
  ).split(' '),
);

/** A name as SQL reads it: bare when Postgres would fold it to itself and it
 *  is no keyword, quoted otherwise. */
export function ident(name: string): string {
  return /^[a-z_][a-z0-9_]*$/.test(name) && !KEYWORDS.has(name) ? name : `"${name.replaceAll('"', '""')}"`;
}

/** One read-only statement against the database, as its owner, and its result. */
function SqlView({ cluster, namespace, name, database, schema, table }: At): ReactNode {
  const [text, setText] = useState(() => `SELECT * FROM ${ident(schema)}.${ident(table)}`);
  const [ran, setRan] = useState<{ statement: string; answer?: StatementAnswer; error?: unknown; ms?: number; running: boolean } | undefined>(undefined);
  const [cell, setCell] = useState<{ row: number; column: number } | undefined>(undefined);
  const abort = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => abort.current?.abort(), []);
  const check = useQuery({
    queryKey: ['cnpg', 'statement-check', cluster, namespace, name, database],
    queryFn: ({ signal }) => checkStatement(cluster, namespace, name, database, signal),
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    retry: false,
  });

  const run = (): void => {
    const statement = text.trim();
    if (statement === '' || ran?.running === true) return;
    abort.current?.abort();
    const controller = new AbortController();
    abort.current = controller;
    setCell(undefined);
    setRan({ statement, running: true });
    const started = performance.now();
    runStatement(cluster, namespace, name, database, statement, controller.signal).then(
      (answer) => setRan({ statement, answer, ms: Math.round(performance.now() - started), running: false }),
      (error: unknown) => {
        if (!controller.signal.aborted) setRan({ statement, error, running: false });
      },
    );
  };
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>): void => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) {
      e.preventDefault();
      run();
    }
  };

  if (check.isError) {
    const e = check.error;
    const off = e instanceof CnpgProblem && (SQL_OFF.has(e.code) || e.kind === 'refusal');
    return off ? (
      <p className="text-sm text-warn" data-sql-off={e.code} title={e.detail}>
        {e.message}
      </p>
    ) : (
      <Problem error={e} onRetry={() => void check.refetch()} />
    );
  }
  if (check.data === undefined) return <Pending what="whether this database takes SQL" />;

  const a = ran?.answer;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2" data-window-sql="">
      <div className="flex items-start gap-2 max-sm:flex-col">
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKey}
          rows={4}
          spellCheck={false}
          aria-label="Statement"
          data-statement=""
          className={`min-h-16 w-full flex-1 resize-y rounded-md border border-line bg-bg p-2 font-mono text-xs ${focusRing}`}
        />
        <button type="button" className={`${btnPrimary} max-sm:self-end`} onClick={run} disabled={ran?.running === true || text.trim() === ''} title={applePlatform() ? '⌘Enter' : 'Ctrl+Enter'} data-run="">
          {ran?.running === true ? 'Running…' : 'Run'}
        </button>
      </div>
      {ran === undefined ? null : ran.running ? (
        <Pending what="the statement" />
      ) : ran.error !== undefined ? (
        <StatementError statement={ran.statement} error={ran.error} />
      ) : a === undefined ? null : (
        <>
          <Grid columns={a.columns} rows={a.rows} cell={cell} onCell={setCell} />
          {cell === undefined ? null : <CellDetail key={`${String(cell.row)}:${String(cell.column)}`} column={a.columns[cell.column]} value={a.rows[cell.row]?.[cell.column]} onClose={() => setCell(undefined)} />}
          <div className="flex flex-wrap items-center gap-2" data-sql-result="">
            <Pill neutral="muted">{a.more ? `${a.rows.length.toLocaleString('en-US')}+ rows` : `${String(a.rows.length)} rows`}</Pill>
            {a.clipped === true ? <Pill tone="warn" title="Cut short to stay under 4 MiB">4 MiB</Pill> : null}
            <Pill neutral="muted">{`${String(ran.ms ?? 0)} ms`}</Pill>
          </div>
        </>
      )}
    </div>
  );
}

/** Postgres' error, with the statement's line under it marked where Postgres placed it. */
function StatementError({ statement, error }: { statement: string; error: unknown }): ReactNode {
  if (!(error instanceof CnpgProblem)) return <Problem error={error} />;
  const at = error.position;
  let line: { text: string; column: number; number: number } | undefined;
  if (at !== undefined && at <= statement.length + 1) {
    const before = statement.slice(0, at - 1);
    const start = before.lastIndexOf('\n') + 1;
    const end = statement.indexOf('\n', start);
    line = { text: statement.slice(start, end < 0 ? undefined : end), column: at - 1 - start, number: before.split('\n').length };
  }
  return (
    <div className="flex flex-col gap-1 rounded-md border border-bad/45 bg-bad/10 px-3 py-2" data-sql-error={error.code} role="alert">
      <p className="text-sm" title={error.detail}>
        {error.message}
      </p>
      {line === undefined ? null : (
        <pre className="overflow-x-auto font-mono text-xs" data-sql-position={String(at)} title={`Line ${String(line.number)}, column ${String(line.column + 1)}`}>
          {line.text}
          {'\n'}
          <span className="text-bad">{`${line.text.slice(0, line.column).replace(/[^\t]/g, ' ')}^`}</span>
        </pre>
      )}
    </div>
  );
}

const OPS: readonly { op: FilterOp; word: string }[] = [
  { op: 'eq', word: '=' },
  { op: 'ne', word: '≠' },
  { op: 'lt', word: '<' },
  { op: 'gt', word: '>' },
  { op: 'le', word: '≤' },
  { op: 'ge', word: '≥' },
  { op: 'contains', word: 'contains' },
  { op: 'starts', word: 'starts with' },
  { op: 'null', word: 'is null' },
  { op: 'notnull', word: 'is not null' },
];
const NO_VALUE: ReadonlySet<FilterOp> = new Set(['null', 'notnull']);
const opWord = (op: FilterOp): string => OPS.find((o) => o.op === op)?.word ?? op;

function RowsView({ cluster, namespace, name, database, schema, table }: At): ReactNode {
  const [filters, setFilters] = useState<Filter[]>([]);
  const [sort, setSort] = useState<Sort | undefined>(undefined);
  const [cursors, setCursors] = useState<string[]>(['']);
  const [cell, setCell] = useState<{ row: number; column: number } | undefined>(undefined);
  const cursor = cursors[cursors.length - 1] ?? '';
  const query = useQuery({
    queryKey: ['cnpg', 'window-rows', cluster, namespace, name, database, schema, table, cursor, JSON.stringify(filters), JSON.stringify(sort ?? null)],
    queryFn: async ({ signal }) => {
      const started = performance.now();
      const rows = await getRows(cluster, namespace, name, { database, schema, table, cursor, filters, ...(sort === undefined ? {} : { sort }) }, signal);
      return { rows, ms: Math.round(performance.now() - started) };
    },
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    retry: false,
    placeholderData: keepPreviousData,
  });
  const restart = (): void => {
    setCursors(['']);
    setCell(undefined);
  };
  const r = query.data?.rows;
  const columns = r?.columns ?? [];

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2" data-window-rows="">
      <FilterBar
        columns={columns}
        filters={filters}
        onAdd={(f) => {
          setFilters((all) => [...all, f]);
          restart();
        }}
        onRemove={(i) => {
          setFilters((all) => all.filter((_, at) => at !== i));
          restart();
        }}
      />
      {query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : r === undefined ? (
        <Pending what={`${schema}.${table}`} />
      ) : (
        <>
          <Grid
            columns={r.columns}
            rows={r.rows}
            cell={cell}
            onCell={setCell}
            sort={sort}
            onSort={(column) => {
              setSort((s) => (s?.column !== column ? { column } : s.desc === true ? undefined : { column, desc: true }));
              restart();
            }}
          />
          {cell === undefined ? null : <CellDetail key={`${String(cell.row)}:${String(cell.column)}`} column={r.columns[cell.column]} value={r.rows[cell.row]?.[cell.column]} onClose={() => setCell(undefined)} />}
          <div className="flex flex-wrap items-center gap-2" data-window-pager="">
            <span className="text-muted tabular-nums">{range(r)}</span>
            <Pill neutral="muted">{`${String(r.rows.length)} rows`}</Pill>
            <Pill neutral="muted">{`${String(query.data?.ms ?? 0)} ms`}</Pill>
            <Reach rows={r} />
            <span className="ml-auto flex items-center gap-1">
              <button
                type="button"
                className={btnSecondary}
                aria-label="Previous page"
                disabled={cursors.length < 2 || query.isFetching}
                onClick={() => {
                  setCell(undefined);
                  setCursors((c) => c.slice(0, -1));
                }}
              >
                ‹
              </button>
              <button
                type="button"
                className={btnSecondary}
                aria-label="Next page"
                disabled={r.next === undefined || !r.more || query.isFetching}
                onClick={() => {
                  const next = r.next;
                  if (next === undefined) return;
                  setCell(undefined);
                  setCursors((c) => [...c, next]);
                }}
              >
                ›
              </button>
            </span>
          </div>
        </>
      )}
    </div>
  );
}

function FilterBar({
  columns,
  filters,
  onAdd,
  onRemove,
}: {
  columns: readonly Column[];
  filters: readonly Filter[];
  onAdd: (f: Filter) => void;
  onRemove: (i: number) => void;
}): ReactNode {
  const [column, setColumn] = useState('');
  const [op, setOp] = useState<FilterOp>('contains');
  const [value, setValue] = useState('');
  const picked = column === '' ? (columns[0]?.name ?? '') : column;
  const add = (): void => {
    if (picked === '' || (!NO_VALUE.has(op) && value === '')) return;
    onAdd({ column: picked, op, ...(NO_VALUE.has(op) ? {} : { value }) });
    setValue('');
  };
  const field = `rounded-md border border-line bg-panel-2 px-2 py-1 ${focusRing}`;
  return (
    <div className="flex flex-col gap-1">
      <form
        className="flex flex-wrap items-center gap-1"
        onSubmit={(e) => {
          e.preventDefault();
          add();
        }}
      >
        <select aria-label="Filter column" className={field} value={picked} onChange={(e) => setColumn(e.target.value)}>
          {columns.map((c) => (
            <option key={c.name} value={c.name}>
              {c.name}
            </option>
          ))}
        </select>
        <select aria-label="Filter operator" className={field} value={op} onChange={(e) => setOp(e.target.value as FilterOp)}>
          {OPS.map((o) => (
            <option key={o.op} value={o.op}>
              {o.word}
            </option>
          ))}
        </select>
        {NO_VALUE.has(op) ? null : <input aria-label="Filter value" className={`${field} min-w-0 flex-1 basis-32 font-mono`} value={value} onChange={(e) => setValue(e.target.value)} />}
        <button type="submit" className={btnSecondary} disabled={picked === '' || (!NO_VALUE.has(op) && value === '')}>
          + filter
        </button>
      </form>
      {filters.length === 0 ? null : (
        <ul className="flex flex-wrap gap-1" aria-label="Filters">
          {filters.map((f, i) => (
            <li key={`${f.column}-${String(i)}`} className="flex items-center gap-1 rounded-md border border-line bg-panel-2 px-1.5 py-0.5 font-mono" data-filter={`${f.column} ${f.op}`}>
              <span>{f.column}</span>
              <span className="text-muted">{opWord(f.op)}</span>
              {f.value === undefined ? null : <span>{f.value}</span>}
              <CloseButton onClick={() => onRemove(i)} label={`Remove the filter on ${f.column}`} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The rows as a table: a header that sorts when it may, a cell that opens. */
function Grid({
  columns,
  rows,
  cell,
  onCell,
  sort,
  onSort,
}: {
  columns: readonly Column[];
  rows: readonly (readonly Cell[])[];
  cell: { row: number; column: number } | undefined;
  onCell: (c: { row: number; column: number }) => void;
  sort?: Sort | undefined;
  onSort?: (column: string) => void;
}): ReactNode {
  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-md border border-line">
      <table className={`${TABLE} w-max min-w-full`}>
        <thead className="sticky top-0 bg-panel-2">
          <tr className={HEAD_ROW}>
            {columns.map((c, j) => {
              const on = sort?.column === c.name;
              const mark = on ? (sort.desc === true ? '▼' : '▲') : '';
              return (
                <th key={`${c.name}-${String(j)}`} className={headCell()} title={c.type} aria-sort={on ? (sort.desc === true ? 'descending' : 'ascending') : undefined}>
                  {onSort === undefined ? (
                    <span className="font-mono text-fg normal-case">{c.name}</span>
                  ) : (
                    <button type="button" className={`flex items-center gap-1 font-mono text-fg normal-case ${focusRing}`} onClick={() => onSort(c.name)} data-sort={c.name}>
                      {c.name}
                      {mark === '' ? null : <span aria-hidden="true">{mark}</span>}
                    </button>
                  )}
                  <span className="block font-mono text-2xs normal-case">{c.type}</span>
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => (
            <tr key={i} className={ROW}>
              {row.map((value, j) => (
                <td key={j} className={`${bodyCell(true)} ${cellLook(columns[j]?.type, cell?.row === i && cell.column === j)}`} onClick={() => onCell({ row: i, column: j })} data-cell={`${String(i)}:${String(j)}`}>
                  <CellValue value={value} type={columns[j]?.type ?? ''} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
