import { useEffect, useLayoutEffect, useRef, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react';
import { flushSync } from 'react-dom';

import { scrollParent } from '../components/useRowWindow';

export type Span = readonly [from: number, to: number];

/**
 * A strip of time one drags a window over: columns for how much happened, two
 * handles for where one looks. A press on the strip moves the nearer handle, a
 * handle is a slider for the keyboard, and the whole strip is no filter.
 *
 * A key leaves the strip where it is on the screen: what grows above it is
 * scrolled past.
 */
export function TimeBrush({
  bins,
  span,
  onSpan,
  onHold,
  say,
  label,
  ticks,
  marks,
  tall = false,
}: {
  bins: readonly number[];
  span: Span;
  onSpan: (next: Span) => void;
  /** A press began, before it moves anything, or ended; or a key is about to move a handle, until the handle is left. What is held is let go with the strip too. */
  onHold?: ((on: boolean, by: 'press' | 'key') => void) | undefined;
  /** A bin's time, for the handle's value and the columns' hover. */
  say: (bin: number) => string;
  label: string;
  ticks: readonly { at: number; label: string }[];
  /** Drawn over the columns, on the same width. */
  marks?: ReactNode;
  tall?: boolean;
}): ReactNode {
  const box = useRef<HTMLDivElement>(null);
  const held = useRef<0 | 1 | null>(null);
  // No handle says it is left when the strip goes away under it.
  const latest = useRef(onHold);
  useLayoutEffect(() => {
    latest.current = onHold;
  });
  useEffect(() => () => latest.current?.(false, 'key'), []);
  const n = bins.length;
  const top = Math.max(1, ...bins);
  const [from, to] = span;
  const put = (which: 0 | 1, bin: number) => onSpan(which === 0 ? [Math.max(0, Math.min(to - 1, bin)), to] : [from, Math.min(n, Math.max(from + 1, bin))]);
  const binAt = (e: PointerEvent) => {
    const r = box.current?.getBoundingClientRect();
    return r === undefined ? 0 : Math.round(((e.clientX - r.left) / r.width) * n);
  };
  const down = (e: PointerEvent<HTMLDivElement>) => {
    const bin = binAt(e);
    onHold?.(true, 'press');
    held.current = Math.abs(bin - from) <= Math.abs(bin - to) ? 0 : 1;
    e.currentTarget.setPointerCapture(e.pointerId);
    put(held.current, bin);
  };
  const move = (e: PointerEvent<HTMLDivElement>) => {
    if (held.current !== null) put(held.current, binAt(e));
  };
  const up = () => {
    held.current = null;
    onHold?.(false, 'press');
  };
  const key = (which: 0 | 1) => (e: KeyboardEvent) => {
    const at = which === 0 ? from : to;
    const next = { ArrowLeft: at - 1, ArrowDown: at - 1, ArrowRight: at + 1, ArrowUp: at + 1, PageDown: at - 5, PageUp: at + 5, Home: 0, End: n }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    onHold?.(true, 'key');
    const top = box.current?.getBoundingClientRect().top ?? 0;
    flushSync(() => put(which, next));
    const moved = (box.current?.getBoundingClientRect().top ?? 0) - top;
    if (moved !== 0) (scrollParent(box.current) ?? document.documentElement).scrollTop += moved;
  };
  // A press elsewhere on the strip takes the keyboard from the handle, and holds by itself.
  const leave = () => {
    if (held.current === null) onHold?.(false, 'key');
  };
  const pct = (bin: number) => `${String((bin / n) * 100)}%`;
  return (
    <div className="flex min-w-0 flex-col gap-1" data-brush={`${String(from)}-${String(to)}`}>
      <div ref={box} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} className={`relative touch-pan-y cursor-ew-resize select-none ${tall ? 'h-32' : 'h-20'}`}>
        <div className="absolute inset-0 flex items-end gap-0.5 border-b border-line">
          {bins.map((v, i) => (
            <span
              key={i}
              title={`${v === 0 ? '0' : v < 1 ? '<1' : `≈ ${String(Math.round(v))}`} · ${say(i)}`}
              className={`min-w-0 flex-1 rounded-t-xs ${v === 0 ? '' : i >= from && i < to ? 'bg-warn' : 'bg-muted/40'}`}
              style={{ height: v === 0 ? 0 : `${String(Math.max(3, (v / top) * 100))}%` }}
            />
          ))}
        </div>
        <div className="pointer-events-none absolute inset-y-0 border-x border-accent bg-accent/10" style={{ left: pct(from), right: `${String(100 - (to / n) * 100)}%` }} />
        {marks}
        {([0, 1] as const).map((which) => (
          <span
            key={which}
            role="slider"
            tabIndex={0}
            aria-label={`${label}: ${which === 0 ? 'from' : 'to'}`}
            aria-valuemin={0}
            aria-valuemax={n}
            aria-valuenow={which === 0 ? from : to}
            aria-valuetext={say(which === 0 ? from : to)}
            onKeyDown={key(which)}
            onBlur={leave}
            className="absolute top-1/2 h-8 w-2.5 -translate-x-1/2 -translate-y-1/2 rounded-sm border border-accent bg-panel-2 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            style={{ left: pct(which === 0 ? from : to) }}
          />
        ))}
      </div>
      {ticks.length === 0 ? null : (
        <div className="relative h-4 text-2xs text-muted tabular-nums">
          {ticks.map((t, i) => (
            <span key={t.at} className={`absolute whitespace-nowrap ${i === 0 ? '' : i === ticks.length - 1 ? '-translate-x-full' : '-translate-x-1/2'} ${i % 2 === 1 && i < ticks.length - 1 ? 'max-sm:hidden' : ''}`} style={{ left: `${String(t.at)}%` }}>
              {t.label}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
