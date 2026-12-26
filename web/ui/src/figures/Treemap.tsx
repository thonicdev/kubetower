import type { ReactNode } from 'react';
import { Link } from 'react-router';

import { Mark, ink, shade, type Level } from './level';
import { useWidth } from './useWidth';

export interface Area {
  key: string;
  value: number;
  level: Level;
  label: string;
  sub: string;
  to?: string;
  title?: string;
}

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** Areas laid out as near square as they come (Bruls' squarified treemap). */
export function squarify(values: readonly number[], w: number, h: number): Box[] {
  const sum = values.reduce((a, b) => a + b, 0);
  if (sum <= 0 || w <= 0 || h <= 0) return [];
  const areas = values.map((v) => (v / sum) * w * h);
  const out: Box[] = [];
  let [x, y, rw, rh] = [0, 0, w, h];
  let i = 0;
  while (i < areas.length) {
    const side = Math.min(rw, rh);
    let row: number[] = [];
    let worst = Infinity;
    for (let j = i; j < areas.length; j += 1) {
      const next = [...row, areas[j] ?? 0];
      const total = next.reduce((a, b) => a + b, 0);
      const ratio = Math.max((side * side * Math.max(...next)) / (total * total), (total * total) / (side * side * Math.max(1e-6, Math.min(...next))));
      if (ratio > worst) break;
      row = next;
      worst = ratio;
    }
    const total = row.reduce((a, b) => a + b, 0);
    const thick = total / side;
    let at = 0;
    for (const a of row) {
      const long = a / thick;
      out.push(rw >= rh ? { x, y: y + at, w: thick, h: long } : { x: x + at, y, w: long, h: thick });
      at += long;
    }
    if (rw >= rh) {
      x += thick;
      rw -= thick;
    } else {
      y += thick;
      rh -= thick;
    }
    i += row.length;
  }
  return out;
}

/** Size by area, a state by its mark and its color. What has no size is not
 *  here: the caller says it beside, never as an empty box. */
export function Treemap({ areas, height, label, old = false }: { areas: readonly Area[]; height: number; label: string; old?: boolean }): ReactNode {
  const [ref, width] = useWidth<HTMLUListElement>();
  const sorted = [...areas].filter((a) => a.value > 0).sort((a, b) => b.value - a.value);
  const boxes = squarify(sorted.map((a) => a.value), width, height);
  return (
    <ul ref={ref} aria-label={label} className={`relative w-full ${old ? 'opacity-60 grayscale' : ''}`} style={{ height }} data-treemap={sorted.length}>
      {boxes.map((b, i) => {
        const a = sorted[i];
        if (a === undefined) return null;
        const roomy = b.w > 84 && b.h > 40;
        const color = ink(a.level);
        const inside = (
          <>
            {roomy ? (
              <>
                <span className="flex min-w-0 items-center gap-1.5">
                  {a.level === 'ok' ? null : <Mark level={a.level} />}
                  <span className="truncate text-xs font-semibold">{a.label}</span>
                </span>
                <span className="truncate text-2xs text-muted tabular-nums">{a.sub}</span>
              </>
            ) : a.level === 'ok' || b.w < 20 || b.h < 20 ? null : (
              <Mark level={a.level} />
            )}
          </>
        );
        const look = `flex size-full flex-col overflow-hidden rounded-md ${roomy ? 'p-2' : 'items-center justify-center'}`;
        const style = { background: shade(color, a.level === 'ok' ? 20 : 26), boxShadow: `inset 0 0 0 1px ${shade(color, a.level === 'ok' ? 42 : 100)}` };
        return (
          <li key={a.key} className="absolute p-px" style={{ left: b.x, top: b.y, width: b.w, height: b.h }} data-area={a.key} data-level={a.level}>
            {a.to === undefined ? (
              <span className={look} style={style} title={a.title ?? `${a.label} · ${a.sub}`}>
                {inside}
              </span>
            ) : (
              <Link to={a.to} aria-label={`${a.label}, ${a.sub}`} title={a.title ?? `${a.label} · ${a.sub}`} className={`${look} hover:brightness-125 focus-visible:outline-2 focus-visible:outline-accent`} style={style}>
                {inside}
              </Link>
            )}
          </li>
        );
      })}
    </ul>
  );
}
