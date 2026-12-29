import type { ReactNode } from 'react';
import { useParams } from 'react-router';

import { useCapabilities } from '../../api';
import { PageHeader } from '../../components/PageHeader';
import { focusRing } from '../../focus';
import { Pill } from '../../components/Pill';
import { bodyCell, headCell, HEAD_ROW, ROW, TABLE } from '../../components/tableLook';
import { ExtraGlyph, NotRefreshed } from '../settings/extraParts';
import { shortHash, useCustomExtras, useCustomView, type CustomSeries, type CustomView, type CustomViewDecl } from './data';

/**
 * One custom extra's page, `/c/:cluster/x/custom/:id`: each view its manifest
 * declares, drawn by the console (`useCustomView`), in the manifest's order.
 * Only an active extra has one; anything else is one short line.
 */
export function CustomExtraPage(): ReactNode {
  const { cluster = '', id = '' } = useParams();
  const capabilities = useCapabilities();
  const list = useCustomExtras();
  const extra = list.data?.find((one) => one.id === id && one.state === 'active');

  // The list is asked once the capabilities have answered, or failed
  // (`useCustomExtras`): until then it is a read under way, retries included.
  // Once they say the console is shared it is never asked: the query stays
  // pending and idle, which is an absent list.
  const unknown = capabilities.data === undefined && !capabilities.isError;
  if (unknown || (list.isPending && list.fetchStatus !== 'idle')) {
    return (
      <p role="status" className="p-3 text-sm text-muted">
        Reading…
      </p>
    );
  }
  // A refetch that fails keeps a page already drawn from the data still held.
  if (list.isError && extra === undefined) {
    return (
      <p role="alert" className="truncate p-3 text-sm text-bad" data-custom-page-failed="" title={list.error.message}>
        {list.error.message}
      </p>
    );
  }
  if (extra?.manifest === undefined) {
    return (
      <p role="status" className="p-3 text-sm text-muted" data-custom-page-absent={id}>
        No active custom extra {id}
      </p>
    );
  }
  return (
    <div className="flex min-w-0 flex-col" data-custom-page={extra.id}>
      <PageHeader
        heading="h1"
        extra
        kind="Custom extra"
        name={extra.name}
        cluster={cluster}
        badges={
          <>
            <Pill neutral="muted">{extra.version}</Pill>
            <span className="font-mono">
              <Pill neutral="muted" title={`sha256 ${extra.sha256}`}>
                {shortHash(extra.sha256)}
              </Pill>
            </span>
            {list.isError ? (
              <span role="status" data-custom-page-stale="">
                <NotRefreshed error={list.error} />
              </span>
            ) : null}
          </>
        }
        actions={<ExtraGlyph name="extra" on size="title" />}
      />
      <ul className="grid min-w-0 grid-cols-1 gap-3 p-3 lg:grid-cols-2">
        {extra.manifest.views.map((view) => (
          <ViewTile key={view.id} cluster={cluster} id={extra.id} view={view} />
        ))}
      </ul>
    </div>
  );
}

function ViewTile({ cluster, id, view }: { cluster: string; id: string; view: CustomViewDecl }): ReactNode {
  const drawn = useCustomView(cluster, id, view.id);
  const wide = view.widget === 'table' || view.widget === 'objects';
  return (
    <li
      data-custom-view={view.id}
      data-widget={view.widget}
      className={`flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-panel p-3 ${wide ? 'lg:col-span-2' : ''}`}
    >
      <h2 className="truncate text-sm font-medium" title={view.title}>
        {view.title}
      </h2>
      {drawn.isPending ? (
        <p role="status" className="text-xs text-muted">
          Reading…
        </p>
      ) : drawn.isError ? (
        <p role="alert" className="truncate text-xs text-bad" data-custom-view-failed="" title={drawn.error.message}>
          {drawn.error.message}
        </p>
      ) : drawn.data.state !== 'ok' ? (
        <p
          role="alert"
          className="truncate text-xs text-warn"
          data-custom-view-state={drawn.data.state}
          title={drawn.data.reason.message}
        >
          {drawn.data.reason.message}
        </p>
      ) : (
        <Widget view={drawn.data.data} source={view.source} />
      )}
    </li>
  );
}

/** `source` is the id of the query the view reads: a series with no label is
 *  named after it. */
export function Widget({ view, source }: { view: CustomView; source: string }): ReactNode {
  const warnings = view.warnings ?? [];
  if (warnings.length === 0) return <Drawing view={view} source={source} />;
  // No series beside a warning is not "No data": the mark is drawn alone.
  const none = view.series.every((one) => one.points.length === 0);
  return (
    <>
      <Partial warnings={warnings} />
      {none ? null : <Drawing view={view} source={source} />}
    </>
  );
}

/** The mark of an answer Prometheus gave with warnings; pressed, it opens
 *  them, as a finger has no tooltip. */
function Partial({ warnings }: { warnings: readonly string[] }): ReactNode {
  return (
    <details className="group/partial min-w-0 text-xs" data-custom-partial="">
      <summary className={`flex w-fit cursor-pointer items-center gap-1 rounded-full text-warn pointer-coarse:min-h-11 ${focusRing}`} title={warnings.join('\n')}>
        <span aria-hidden="true" className="group-open/partial:rotate-90">
          ▸
        </span>
        <Pill tone="warn">Partial</Pill>
      </summary>
      <ul className="mt-1 flex flex-col gap-1 break-words text-muted">
        {warnings.map((warning, index) => (
          <li key={index}>{warning}</li>
        ))}
      </ul>
    </details>
  );
}

function Drawing({ view, source }: { view: CustomView; source: string }): ReactNode {
  switch (view.widget) {
    case 'timeseries':
      return <TimeSeries view={view} source={source} />;
    case 'value':
      return <Value view={view} />;
    case 'table':
      return <SeriesTable view={view} source={source} />;
    case 'objects':
      return <Objects view={view} />;
  }
}

/** The tones the lines take, in order. Full class strings: Tailwind reads
 *  them from the source. */
const STROKES = ['stroke-accent', 'stroke-ok', 'stroke-warn', 'stroke-bad', 'stroke-plate-violet-pale', 'stroke-plate-teal-pale'];
const DOTS = ['bg-accent', 'bg-ok', 'bg-warn', 'bg-bad', 'bg-plate-violet-pale', 'bg-plate-teal-pale'];

/** A series' name: its labels, `key=value, …`; one with only a metric name
 *  takes that name, and one with none (a `sum(...)`) the id of the query it
 *  came from. */
export function seriesLabel(series: CustomSeries, source: string): string {
  const entries = Object.entries(series.labels).filter(([key]) => key !== '__name__');
  if (entries.length === 0) return series.labels['__name__'] ?? source;
  return entries.map(([key, value]) => `${key}=${value}`).join(', ');
}

/** A number as a view draws it: at most four significant digits past the
 *  integer part, no trailing zeros. */
export function formatValue(value: number): string {
  if (!Number.isFinite(value)) return String(value);
  const abs = Math.abs(value);
  if (abs !== 0 && (abs >= 1e9 || abs < 1e-3)) return value.toExponential(2);
  return Number(value.toFixed(abs >= 100 ? 1 : 3)).toString();
}

/**
 * The lines, as the server placed them: every point's `x` and `y` are already
 * from 0 to 1 (the arithmetic stays in Go), so the drawing only flips
 * `y` for the screen.
 */
function TimeSeries({ view, source }: { view: CustomView; source: string }): ReactNode {
  if (view.series.length === 0) return <Empty />;
  return (
    <div className="flex min-w-0 flex-col gap-2" data-custom-chart="">
      <div className="flex items-stretch gap-2">
        <div className="flex flex-col justify-between text-right font-mono text-2xs text-muted">
          <span data-custom-max="">{formatValue(view.max)}</span>
          <span data-custom-min="">{formatValue(view.min)}</span>
        </div>
        <svg
          viewBox="0 0 1 1"
          preserveAspectRatio="none"
          role="img"
          aria-label={view.title}
          className="h-40 min-w-0 flex-1 rounded-md border border-line"
        >
          {view.series.map((series, index) => (
            <polyline
              key={`${String(index)}:${seriesLabel(series, source)}`}
              data-custom-line={seriesLabel(series, source)}
              points={series.points.map((point) => `${point.x},${1 - point.y}`).join(' ')}
              fill="none"
              vectorEffect="non-scaling-stroke"
              strokeWidth={1.5}
              className={STROKES[index % STROKES.length]}
            />
          ))}
        </svg>
      </div>
      <Legend series={view.series} source={source} />
      {view.cut ? <Cut /> : null}
    </div>
  );
}

function Legend({ series, source }: { series: readonly CustomSeries[]; source: string }): ReactNode {
  return (
    <ul className="flex min-w-0 flex-wrap gap-x-3 gap-y-1 text-2xs text-muted">
      {series.map((one, index) => {
        const label = seriesLabel(one, source);
        return (
          <li key={`${String(index)}:${label}`} className="flex min-w-0 items-center gap-1">
            <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${DOTS[index % DOTS.length]}`} />
            <span className="truncate font-mono" title={label}>
              {label}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

function last(series: CustomSeries): number | undefined {
  return series.points.at(-1)?.v;
}

function Value({ view }: { view: CustomView }): ReactNode {
  const first = view.series[0];
  const value = first === undefined ? undefined : last(first);
  if (first === undefined || value === undefined) return <Empty />;
  return (
    <p className="flex min-w-0 items-baseline gap-2" data-custom-value={value}>
      <span className="text-2xl font-semibold tabular-nums">{formatValue(value)}</span>
      {view.series.length > 1 ? <Pill neutral="muted">+{view.series.length - 1}</Pill> : null}
    </p>
  );
}

function SeriesTable({ view, source }: { view: CustomView; source: string }): ReactNode {
  if (view.series.length === 0) return <Empty />;
  return (
    <div className="min-w-0 overflow-x-auto">
      <table className={`${TABLE} w-full`} data-custom-table="">
        <tbody>
          {view.series.map((series, index) => {
            const label = seriesLabel(series, source);
            const value = last(series);
            return (
              <tr key={`${String(index)}:${label}`} className={ROW}>
                <td className={`${bodyCell(true)} truncate font-mono text-muted`} title={label}>
                  {label}
                </td>
                <td className={`${bodyCell(true)} w-24 text-right tabular-nums`}>{value === undefined ? '—' : formatValue(value)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {view.cut ? <Cut /> : null}
    </div>
  );
}

function Objects({ view }: { view: CustomView }): ReactNode {
  // Narrowed to the namespaces the person may list and left with nothing:
  // the mark says so, where "No data" would say the cluster holds none.
  if (view.rows.length === 0) return view.cut ? <Cut /> : <Empty />;
  return (
    <div className="min-w-0 overflow-x-auto">
      <table className={`${TABLE} w-full`} data-custom-objects="">
        <thead>
          <tr className={HEAD_ROW}>
            {view.columns.map((column) => (
              <th key={column} scope="col" className={headCell()}>
                {column}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {view.rows.map((row, index) => (
            <tr key={index} className={ROW}>
              {row.map((cell, column) => (
                <td key={column} className={`${bodyCell(true)} truncate font-mono`} title={cell}>
                  {cell}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {view.cut ? <Cut /> : null}
    </div>
  );
}

function Empty(): ReactNode {
  return (
    <p className="text-xs text-muted" data-custom-empty="">
      No data
    </p>
  );
}

function Cut(): ReactNode {
  return (
    <span data-custom-cut="">
      <Pill neutral="muted">cut</Pill>
    </span>
  );
}
