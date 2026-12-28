import type { ReactNode } from 'react';

import { fraction, readingText } from '../../components/Reading';

import type { CapacityCell, MetricsPanel } from './data';
import { ToneDot, unchartable } from './Bits';
import { measured, ReadingText } from './Reading';
import { RefLink } from './RefLink';

const ARC: Readonly<Record<string, string>> = { ok: 'text-ok', warn: 'text-warn', bad: 'text-bad', muted: 'text-muted' };

const SIZE = 40;
const RADIUS = 16;
const CIRCUMFERENCE = 2 * Math.PI * RADIUS;
const USED_RADIUS = 10.5;
const USED_CIRCUMFERENCE = 2 * Math.PI * USED_RADIUS;

/** One tile's frame: as low as three lines of text. */
export const TILE = 'grid min-h-18 min-w-0 grid-cols-[auto_auto_minmax(0,1fr)] items-center gap-3 rounded-lg border border-line bg-panel px-3 py-1.5';

/**
 * One resource in a low tile: the ring, what is requested, what is used, and
 * the last hours where the metrics source kept them.
 *
 * Requested against allocatable is the outer arc: it decides whether the next
 * pod schedules, and needs no metrics source. Used is another quantity from
 * another source, so it is the inner arc and a line of its own. A reading
 * nobody took is a dash and its reason, never a zero.
 */
export function CapacityTile({ cell, series, panel }: { cell: CapacityCell; series?: MetricsPanel['series'][number] | undefined; panel?: MetricsPanel | undefined }): ReactNode {
  const { requested, capacity, used } = cell;
  const whole = measured(capacity) && capacity.value > 0 ? capacity : undefined;
  const share = whole !== undefined && measured(requested) ? requested.value / whole.value : undefined;
  const usedShare = whole !== undefined && measured(used) ? used.value / whole.value : undefined;
  // A pod slot is claimed and not consumed: the server sends no usage for it.
  const pods = cell.label === 'Pods';
  const requestedOf = cell.requestedOf !== undefined && cell.requestedOf !== '' ? cell.requestedOf : fraction(readingText(requested), readingText(capacity));
  const usedOf = cell.usedOf !== undefined && cell.usedOf !== '' ? cell.usedOf : fraction(readingText(used), readingText(capacity));
  return (
    <div data-capacity={cell.label} className={TILE}>
      {share === undefined ? (
        <span
          role="img"
          aria-label={`${cell.label}: ${capacity.text ?? requested.text ?? 'not measured'}`}
          title={capacity.text ?? requested.text}
          data-donut-empty="true"
          className="size-11 rounded-full border border-dashed border-line"
        />
      ) : (
        <Ring
          fraction={share}
          used={usedShare}
          tone={cell.tone}
          label={`${cell.label}: ${requested.text ?? ''} of ${capacity.text ?? ''}`}
        />
      )}
      <div className="min-w-0 whitespace-nowrap text-xs text-muted">
        <p className="text-sm font-semibold">{cell.ref === undefined ? cell.label : <RefLink reference={{ ...cell.ref, text: cell.label }} />}</p>
        <p title={share === undefined ? undefined : requestedOf} data-reading="requested">
          {share === undefined ? <ReadingText reading={requested} /> : <b className="text-base leading-tight font-semibold text-fg tabular-nums">{percent(share)}</b>} {pods ? 'of the room' : 'requested'}
        </p>
        {pods ? (
          share === undefined ? null : <p className="tabular-nums">{requestedOf}</p>
        ) : (
          <p title={usedShare === undefined ? undefined : usedOf} data-reading="used" className="truncate">
            {usedShare === undefined ? <ReadingText reading={used} /> : <b className="font-semibold text-accent tabular-nums">{percent(usedShare)}</b>} used
          </p>
        )}
      </div>
      {series === undefined || panel === undefined ? <span /> : <Spark series={series} caption={panel.caption} />}
    </div>
  );
}

function percent(share: number): string {
  return `${String(Math.round(share * 100))}%`;
}

function Ring({ fraction: share, used, tone, label }: { fraction: number; used: number | undefined; tone: string | undefined; label: string }): ReactNode {
  // Clamped for the shape alone: the figure beside it is the real one.
  const arc = (of: number, length: number): string => {
    const filled = Math.min(1, Math.max(0, of)) * length;
    return `${String(filled)} ${String(length - filled)}`;
  };
  const middle = SIZE / 2;
  const turn = `rotate(-90 ${String(middle)} ${String(middle)})`;
  return (
    <svg
      viewBox={`0 0 ${String(SIZE)} ${String(SIZE)}`}
      role="img"
      aria-label={`${label}, ${String(Math.round(share * 100))} percent`}
      data-percent={Math.round(share * 100)}
      className={`size-11 ${ARC[tone ?? 'muted'] ?? 'text-accent'}`}
      fill="none"
    >
      <circle cx={middle} cy={middle} r={RADIUS} stroke="var(--color-line)" strokeWidth={4.5} />
      {used === undefined ? null : (
        <circle data-arc="used" cx={middle} cy={middle} r={USED_RADIUS} stroke="var(--color-accent)" strokeWidth={3.5} strokeDasharray={arc(used, USED_CIRCUMFERENCE)} transform={turn} />
      )}
      <circle data-arc="requested" cx={middle} cy={middle} r={RADIUS} stroke="currentColor" strokeWidth={4.5} strokeDasharray={arc(share, CIRCUMFERENCE)} transform={turn} />
    </svg>
  );
}

/** The window a line covers, in the words its corner has room for: `6 h`. */
function windowOf(series: MetricsPanel['series'][number]): string {
  const minutes = (series.data.stepSeconds * (series.data.values.length - 1)) / 60;
  return minutes >= 60 ? `${String(Math.round(minutes / 60))} h` : `${String(Math.max(1, Math.round(minutes)))} min`;
}

/**
 * A line over the last hours, broken on every gap: a line drawn through a gap
 * would claim samples nobody took. A line whose read failed says so.
 */
export function Spark({ series, caption }: { series: MetricsPanel['series'][number]; caption?: string | undefined }): ReactNode {
  const values = series.data.values;
  const finite = values.filter((value): value is number => value !== null && Number.isFinite(value));
  if (unchartable(series)) return <span />;
  if (finite.length < 2) {
    const failed = finite.length === 0 && series.reason !== undefined && series.reason.code !== 'empty_scope';
    return (
      <p data-state={failed ? 'incomplete' : undefined} title={failed ? series.reason?.message : caption} className="text-right text-xs text-muted">
        {failed ? 'Metrics unavailable' : finite.length === 0 ? 'No metrics' : 'One sample in this window.'}
      </p>
    );
  }
  const low = Math.min(...finite);
  const high = Math.max(...finite);
  const span = high - low === 0 ? 1 : high - low;
  const step = 100 / (values.length - 1);
  const runs: [number, number][][] = [];
  let run: [number, number][] = [];
  values.forEach((value, index) => {
    if (value === null || !Number.isFinite(value)) {
      if (run.length > 1) runs.push(run);
      run = [];
      return;
    }
    run.push([index * step, 30 - ((value - low) / span) * 26]);
  });
  if (run.length > 1) runs.push(run);
  const range = `${low.toFixed(2)} – ${high.toFixed(2)}${series.unit === undefined ? '' : ` ${series.unit}`}`;
  return (
    <figure className="min-w-0" title={[`${series.label}: ${range}`, caption].filter(Boolean).join('\n')}>
      <svg viewBox="0 0 100 38" preserveAspectRatio="none" role="img" aria-label={`${series.label}: ${range}, ${String(finite.length)} samples`} className="h-9 w-full text-accent">
        {runs.map((points) => {
          const line = points.map((point) => point.join(',')).join(' ');
          return (
            <g key={line}>
              <polygon points={`${String(points[0]?.[0])},38 ${line} ${String(points.at(-1)?.[0])},38`} className="fill-current opacity-10" />
              <polyline points={line} fill="none" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
            </g>
          );
        })}
      </svg>
      <figcaption className="text-right text-2xs text-muted">{windowOf(series)}</figcaption>
    </figure>
  );
}

/** A state in the page's first line: a dot, then its words. */
export function HeadState({ tone, children }: { tone: string | undefined; children: ReactNode }): ReactNode {
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs">
      <ToneDot tone={tone} />
      <span className="min-w-0">{children}</span>
    </span>
  );
}
