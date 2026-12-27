import type { ReactNode } from 'react';

import { MarkShape, ink, shade, type Level } from './level';

/**
 * The console's own drawing: the logo's plates. A thing is a stack of plates on
 * a deck; `filled` of `plates` is a measured share (ten plates are a hundred
 * percent), and a stack nothing was measured on is an outline. Every drawing is
 * placed on one grid, `gx` to the lower right and `gy` to the lower left.
 */
export interface Stack {
  key: string;
  gx: number;
  gy: number;
  level: Level;
  /** How many plates it has room for. */
  plates: number;
  /** How many are there; null for a thing that was not measured. */
  filled: number | null;
  /** Half its width, against the grid's; 0.8 by default. */
  size?: number;
  /** A short mark on its top plate: "P". */
  top?: string;
  /** A ring around its foot: the picked one, the controller. */
  ring?: boolean;
  title?: string;
}

export interface Wire {
  key: string;
  from: string;
  to: string;
  level: Level;
  title?: string;
  text?: string | undefined;
}

export interface Deck {
  /** Its corners on the grid. */
  x0: number;
  y0: number;
  x1: number;
  y1: number;
  level: Level;
}

const THICK = 0.2;
const GAP = 0.09;

export function IsoScene({
  stacks,
  wires = [],
  decks = [],
  unit = 20,
  label,
  old = false,
  onPick,
}: {
  stacks: readonly Stack[];
  wires?: readonly Wire[];
  decks?: readonly Deck[];
  /** Half a grid cell's width, in pixels. */
  unit?: number;
  /** What it says; absent on one that only illustrates the words beside it. */
  label?: string | undefined;
  /** Drawn from an answer whose refresh failed: grayed. */
  old?: boolean;
  onPick?: (key: string) => void;
}): ReactNode {
  const px = (gx: number, gy: number) => (gx - gy) * unit;
  const py = (gx: number, gy: number) => ((gx + gy) * unit) / 2;
  const heightOf = (s: Stack) => s.plates * (THICK + GAP) * unit * (s.size ?? 0.8) * 1.25;
  const xs: number[] = [];
  const ys: number[] = [];
  for (const s of stacks) {
    const a = unit * (s.size ?? 0.8);
    const lift = heightOf(s) + (s.level === 'ok' ? 4 : unit * 0.9 + 8);
    xs.push(px(s.gx, s.gy) - a, px(s.gx, s.gy) + a);
    ys.push(py(s.gx, s.gy) - a / 2 - lift, py(s.gx, s.gy) + a / 2 + 4);
  }
  for (const d of decks) {
    xs.push(px(d.x0, d.y1), px(d.x1, d.y0));
    ys.push(py(d.x0, d.y0), py(d.x1, d.y1) + unit * 0.3);
  }
  const x0 = Math.min(...xs) - 3;
  const y0 = Math.min(...ys) - 3;
  const w = Math.max(...xs) + 3 - x0;
  const h = Math.max(...ys) + 3 - y0;
  const at = new Map(stacks.map((s) => [s.key, s]));
  const p = (x: number, y: number) => `${x.toFixed(1)},${y.toFixed(1)}`;

  const deck = (d: Deck, i: number) => {
    const color = d.level === 'ok' ? 'var(--color-muted)' : ink(d.level);
    const [n, e, s, o] = [
      [px(d.x0, d.y0), py(d.x0, d.y0)],
      [px(d.x1, d.y0), py(d.x1, d.y0)],
      [px(d.x1, d.y1), py(d.x1, d.y1)],
      [px(d.x0, d.y1), py(d.x0, d.y1)],
    ] as [[number, number], [number, number], [number, number], [number, number]];
    const t = unit * 0.22;
    return (
      <g key={i} data-deck={d.level}>
        <path d={`M${p(o[0], o[1])} L${p(s[0], s[1])} L${p(e[0], e[1])} L${p(e[0], e[1] + t)} L${p(s[0], s[1] + t)} L${p(o[0], o[1] + t)} Z`} fill={shade(color, d.level === 'ok' ? 22 : 60)} />
        <path d={`M${p(...n)} L${p(...e)} L${p(...s)} L${p(...o)} Z`} fill={shade(color, d.level === 'ok' ? 12 : 20)} stroke={shade(color, d.level === 'ok' ? 30 : 75)} strokeWidth={1} />
      </g>
    );
  };

  // The room left: a frame from the top plate to the full height, its rungs a
  // plate each, and nothing across the face in front.
  const glass = (x: number, from: number, to: number, a: number, step: number, color: string, empty: boolean) => {
    const rungs = Math.round((from - to) / step);
    const rung = a * 0.18;
    return (
      <path
        d={`M${p(x - a, from)} L${p(x - a, to)} L${p(x, to - a / 2)} L${p(x + a, to)} L${p(x + a, from)} ${empty ? `L${p(x, from + a / 2)} Z ` : ''}${Array.from({ length: Math.max(0, rungs) }, (_, i) => `M${p(x - a, to + i * step)} l${p(rung, rung / 2)} M${p(x + a, to + i * step)} l${p(-rung, rung / 2)}`).join(' ')}`}
        fill="none"
        stroke={shade(color, empty ? 85 : 60)}
        strokeWidth={1}
      />
    );
  };

  const plate = (key: string, x: number, y: number, a: number, t: number, color: string) => (
    <g key={key}>
      <path d={`M${p(x - a, y)} L${p(x, y + a / 2)} L${p(x, y + a / 2 + t)} L${p(x - a, y + t)} Z`} fill={shade(color, 78)} />
      <path d={`M${p(x + a, y)} L${p(x, y + a / 2)} L${p(x, y + a / 2 + t)} L${p(x + a, y + t)} Z`} fill={shade(color, 52)} />
      <path d={`M${p(x, y - a / 2)} L${p(x + a, y)} L${p(x, y + a / 2)} L${p(x - a, y)} Z`} fill={`color-mix(in srgb, ${color} 82%, var(--color-plate-ink-light))`} />
    </g>
  );

  const stack = (s: Stack) => {
    const a = unit * (s.size ?? 0.8);
    const t = a * THICK * 1.25;
    const step = a * (THICK + GAP) * 1.25;
    const x = px(s.gx, s.gy);
    const y = py(s.gx, s.gy);
    const color = ink(s.level);
    const full = s.filled === null ? 0 : Math.max(0, Math.min(s.plates, s.filled));
    // The top of the highest plate there is room for, and of the highest there is.
    const topOf = (n: number) => y - (n - 1) * step - t;
    const topY = topOf(s.plates);
    const press = onPick === undefined ? {} : { onClick: () => onPick(s.key), className: 'cursor-pointer' };
    return (
      <g key={s.key} data-stack={s.key} data-level={s.level} data-filled={s.filled === null ? 'unknown' : full} {...press}>
        {s.title === undefined ? null : <title>{s.title}</title>}
        {s.ring === true ? <path d={`M${p(x, y - a * 0.72)} L${p(x + a * 1.44, y)} L${p(x, y + a * 0.72)} L${p(x - a * 1.44, y)} Z`} fill="none" stroke="var(--color-fg)" strokeWidth={1.5} /> : null}
        {s.filled === null ? (
          <path
            d={`M${p(x, topY - a / 2)} L${p(x + a, topY)} L${p(x + a, y)} L${p(x, y + a / 2)} L${p(x - a, y)} L${p(x - a, topY)} Z M${p(x - a, topY)} L${p(x, topY + a / 2)} L${p(x + a, topY)} M${p(x, topY + a / 2)} L${p(x, y + a / 2)}`}
            fill={shade('var(--color-muted)', 8)}
            stroke="var(--color-muted)"
            strokeWidth={1}
            strokeDasharray="3 3"
          />
        ) : (
          <>
            {full < s.plates ? glass(x, full === 0 ? y : topOf(full), topY, a, step, color, full === 0) : null}
            {Array.from({ length: full }, (_, i) => plate(String(i), x, y - i * step - t, a, t, color))}
          </>
        )}
        {s.top === undefined || full === 0 || a < 14 ? null : (
          <text x={x} y={topOf(full) + a * 0.18} textAnchor="middle" fontSize={a * 0.5} fontWeight={700} fill="var(--color-plate-ink-dark)">
            {s.top}
          </text>
        )}
        {s.level === 'ok' || s.level === 'unknown' ? null : <MarkShape level={s.level} x={x} y={topY - a / 2 - Math.max(5, unit * 0.28) - 2} r={Math.max(5, unit * 0.28)} />}
      </g>
    );
  };

  const wire = (l: Wire) => {
    const from = at.get(l.from);
    const to = at.get(l.to);
    if (from === undefined || to === undefined) return null;
    const [ax, ay, bx, by] = [px(from.gx, from.gy), py(from.gx, from.gy), px(to.gx, to.gy), py(to.gx, to.gy)];
    const broken = l.level === 'bad';
    // A stack that carries its own mark says it: the line is only cut.
    const said = to.level !== 'ok' && to.level !== 'unknown';
    const m = [(ax + bx) / 2, (ay + by) / 2] as const;
    return (
      <g key={l.key} data-wire={l.key} data-level={l.level}>
        {l.title === undefined ? null : <title>{l.title}</title>}
        <path
          d={broken ? `M${p(ax, ay)} L${p(ax + (bx - ax) * 0.4, ay + (by - ay) * 0.4)} M${p(ax + (bx - ax) * 0.6, ay + (by - ay) * 0.6)} L${p(bx, by)}` : `M${p(ax, ay)} L${p(bx, by)}`}
          stroke={ink(l.level)}
          strokeWidth={Math.max(2, unit * 0.12)}
          strokeDasharray={l.level === 'ok' || broken ? undefined : '5 4'}
          strokeLinecap="round"
        />
        {broken && !said ? <MarkShape level="bad" x={m[0]} y={m[1]} r={Math.max(4.5, unit * 0.2)} /> : null}
      </g>
    );
  };
  const wireText = (l: Wire) => {
    const from = at.get(l.from);
    const to = at.get(l.to);
    if (l.text === undefined || from === undefined || to === undefined) return null;
    // Under the stack it is about: on the line, a tall neighbor would hide it.
    const x = px(to.gx, to.gy);
    const y = py(to.gx, to.gy) + unit * 0.4 + 10;
    const width = l.text.length * 6.6 + 10;
    return (
      <g key={`t-${l.key}`} data-wire-text={l.key}>
        <rect x={x - width / 2} y={y - 9} width={width} height={18} rx={9} fill="var(--color-panel-2)" stroke="var(--color-line)" />
        <text x={x} y={y + 4} textAnchor="middle" className="fill-fg text-2xs tabular-nums">
          {l.text}
        </text>
      </g>
    );
  };

  return (
    <svg
      {...(label === undefined ? { 'aria-hidden': true } : { role: 'img', 'aria-label': label })}
      viewBox={`${x0.toFixed(1)} ${y0.toFixed(1)} ${w.toFixed(1)} ${h.toFixed(1)}`}
      width={Math.ceil(w)}
      height={Math.ceil(h)}
      className={`h-auto max-w-full shrink-0 ${old ? 'opacity-60 grayscale' : ''}`}
      data-iso=""
      data-old={old ? '' : undefined}
    >
      {decks.map(deck)}
      {wires.map(wire)}
      {[...stacks].sort((a, b) => a.gx + a.gy - (b.gx + b.gy)).map(stack)}
      {wires.map(wireText)}
    </svg>
  );
}

/** `n` places as square as they come, centered on the grid's origin. */
export function places(n: number, step = 2): { gx: number; gy: number }[] {
  const cols = Math.max(1, Math.ceil(Math.sqrt(n)));
  const rows = Math.ceil(n / cols);
  return Array.from({ length: n }, (_, i) => ({ gx: (i % cols) * step - ((cols - 1) * step) / 2, gy: Math.floor(i / cols) * step - ((rows - 1) * step) / 2 }));
}

/** The deck under some stacks, a margin around them. */
export function deckOf(stacks: readonly Stack[], level: Level, margin = 1.3): Deck {
  const gx = stacks.map((s) => s.gx);
  const gy = stacks.map((s) => s.gy);
  return { x0: Math.min(...gx) - margin, y0: Math.min(...gy) - margin, x1: Math.max(...gx) + margin, y1: Math.max(...gy) + margin, level };
}
