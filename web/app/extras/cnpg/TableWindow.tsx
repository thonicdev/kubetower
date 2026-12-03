import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useState, type MouseEvent, type ReactNode } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { CloseButton, Dialog, openPageWindow, useCapabilities, HEAD_ROW, KeyLayer, Pending, Pill, ROW, TABLE, bodyCell, btnPrimary, btnSecondary, focusRing, headCell } from '@kubetower/ui';

import { CellDetail, CellValue, Reach, cellLook, range } from './cells';
import { getRows, runStatement, tableHref, type Cell, type Column, type Filter, type FilterOp, type Result, type Sort } from './data';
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
 * sorted on the server a page at a time, and one read-only statement at a time
 * over the same database. Every read is the SQL door's
 * (`extras/cnpg/filter.go`, `statement.go`).
 */
export function TableWindow({ superuser, onClose, ...at }: At & { superuser: boolean; onClose: () => void }): ReactNode {
  const href = tableHref(at.cluster, at.namespace, at.name, at);
  // The desktop draws the page in a window of its own, signed in; elsewhere,
  // or when it refuses, a browser tab.
  const inWindow = useCapabilities().data?.toolWindow === true;
  const openWindow = (e: MouseEvent): void => {
    if (!inWindow) return;
    e.preventDefault();
    openPageWindow({ path: href }).catch(() => window.open(href, '_blank', 'noopener'));
  };
  return (
    <Dialog title={`${at.name} · ${at.database} · ${at.schema}.${at.table}`} onClose={onClose} size="viewport" layer={KeyLayer.Overlay}>
      <div
        className="flex h-[60vh] w-full min-h-0 flex-col max-sm:h-full" // style-allow: the window's height, under the page's
        data-table-window={`${at.schema}.${at.table}`}
      >
        <Workspace
          at={at}
          superuser={superuser}
          extra={
            <a href={href} target="_blank" rel="noopener" onClick={openWindow} className={`${btnSecondary} ml-auto`} data-new-window="" title="New window" aria-label="New window">
              <span aria-hidden="true">⧉</span>
            </a>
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
        <h1 className="font-mono text-base font-medium">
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
        <Workspace at={at} superuser={false} />
      </div>
    </main>
  );
}

/** Rows and SQL, and what they were read as. */
function Workspace({ at, superuser: known, extra }: { at: At; superuser: boolean; extra?: ReactNode }): ReactNode {
  const { cluster, namespace, name, database, schema, table } = at;
  const [tab, setTab] = useState<'rows' | 'sql'>('rows');
  const [superuser, setSuperuser] = useState(known);
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex gap-1" role="group" aria-label="View">
            {(['rows', 'sql'] as const).map((t) => (
              <button key={t} type="button" aria-pressed={tab === t} className={tab === t ? btnPrimary : btnSecondary} onClick={() => setTab(t)}>
                {t === 'rows' ? 'Rows' : 'SQL'}
              </button>
            ))}
          </div>
          <Pill tone="info">read-only</Pill>
          {superuser ? (
            <span data-superuser="">
              <Pill tone="warn">superuser</Pill>
            </span>
          ) : null}
          {extra}
        </div>
        {tab === 'rows' ? (
          <RowsView cluster={cluster} namespace={namespace} name={name} database={database} schema={schema} table={table} onSuperuser={setSuperuser} />
        ) : (
          <SqlView cluster={cluster} namespace={namespace} name={name} database={database} schema={schema} table={table} onSuperuser={setSuperuser} />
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

function RowsView({ cluster, namespace, name, database, schema, table, onSuperuser }: At & { onSuperuser: (yes: boolean) => void }): ReactNode {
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
  useEffect(() => {
    if (r?.superuser !== undefined) onSuperuser(r.superuser);
  }, [r?.superuser, onSuperuser]);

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
          {cell === undefined ? null : <CellDetail column={r.columns[cell.column]} value={r.rows[cell.row]?.[cell.column]} onClose={() => setCell(undefined)} />}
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

function SqlView({ cluster, namespace, name, database, schema, table, onSuperuser }: At & { onSuperuser: (yes: boolean) => void }): ReactNode {
  const [sql, setSql] = useState(`SELECT * FROM ${quote(schema)}.${quote(table)} LIMIT 100`);
  const [cell, setCell] = useState<{ row: number; column: number } | undefined>(undefined);
  const run = useMutation({
    mutationFn: async (text: string): Promise<{ result: Result; ms: number }> => {
      const started = performance.now();
      const result = await runStatement(cluster, namespace, name, { database, sql: text });
      return { result, ms: Math.round(performance.now() - started) };
    },
    onMutate: () => setCell(undefined),
    onSuccess: ({ result }) => onSuperuser(result.superuser === true),
  });
  const result = run.data?.result;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2" data-window-sql="">
      <form
        className="flex flex-col gap-1"
        onSubmit={(e) => {
          e.preventDefault();
          run.mutate(sql);
        }}
      >
        <textarea
          aria-label="SQL"
          className={`h-24 resize-y rounded-md border border-line bg-panel-2 p-2 font-mono ${focusRing}`}
          spellCheck={false}
          value={sql}
          onChange={(e) => setSql(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
              e.preventDefault();
              run.mutate(sql);
            }
          }}
        />
        <div className="flex items-center gap-2">
          <button type="submit" className={btnPrimary} disabled={run.isPending || sql.trim() === ''}>
            Run <span className="text-2xs opacity-75">⌘↵</span>
          </button>
          {result === undefined || run.isPending ? null : (
            <>
              <Pill neutral="muted">{result.command}</Pill>
              <Pill neutral="muted">{`${String(run.data?.ms ?? 0)} ms`}</Pill>
              {result.more ? <Pill tone="warn">{result.bounded === true ? '4 MiB' : `first ${result.rows.length.toLocaleString('en-US')} rows`}</Pill> : null}
            </>
          )}
        </div>
      </form>
      {run.isError ? (
        <Problem error={run.error} onRetry={() => run.mutate(sql)} />
      ) : run.isPending ? (
        <Pending what="the statement" />
      ) : result === undefined ? null : (
        <>
          <Grid columns={result.columns} rows={result.rows} cell={cell} onCell={setCell} />
          {cell === undefined ? null : <CellDetail column={result.columns[cell.column]} value={result.rows[cell.row]?.[cell.column]} onClose={() => setCell(undefined)} />}
        </>
      )}
    </div>
  );
}

function quote(identifier: string): string {
  return /^[a-z_][a-z0-9_]*$/.test(identifier) ? identifier : `"${identifier.replaceAll('"', '""')}"`;
}
