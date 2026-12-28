import type { CSSProperties, ReactNode } from 'react';

import { ink as levelInk, shade, type Level } from './level';

/**
 * The extras' emblems: each the thing it is about, in the console's isometric
 * blue. One scale and one deck for all: a cell is 10 wide, `x` goes to the lower
 * right, `y` to the lower left, `z` up. `lit` false draws the same shapes as an
 * outline.
 */
const BLUE = 'var(--color-deck)';
const PALE = `color-mix(in srgb, ${BLUE} 45%, var(--color-plate-ink-light))`;
const TOP = `color-mix(in srgb, ${BLUE} 82%, var(--color-plate-ink-light))`;
const LEFT = shade(BLUE, 78);
const RIGHT = shade(BLUE, 50);
const DARK = shade(BLUE, 24);
const EDGE = shade(BLUE, 85);
const GLASS = shade(BLUE, 9);

const X = (x: number, y: number) => (x - y) * 10;
const Y = (x: number, y: number, z: number) => (x + y) * 5 - z * 10;
const at = (x: number, y: number, z = 0) => `${X(x, y).toFixed(1)} ${Y(x, y, z).toFixed(1)}`;

function kit(lit: boolean) {
  const paint = (fill: string) => (lit ? { fill } : { fill: GLASS, stroke: EDGE, strokeWidth: 1, strokeLinejoin: 'round' as const });
  /** A box from a corner: its top, and its two faces that are seen. */
  const box = (x: number, y: number, z: number, w: number, d: number, h: number, on: { top?: ReactNode; left?: ReactNode } = {}) => (
    <g>
      <path d={`M${at(x, y + d, z + h)} L${at(x + w, y + d, z + h)} L${at(x + w, y + d, z)} L${at(x, y + d, z)} Z`} {...paint(LEFT)} />
      <path d={`M${at(x + w, y, z + h)} L${at(x + w, y + d, z + h)} L${at(x + w, y + d, z)} L${at(x + w, y, z)} Z`} {...paint(RIGHT)} />
      <path d={`M${at(x, y, z + h)} L${at(x + w, y, z + h)} L${at(x + w, y + d, z + h)} L${at(x, y + d, z + h)} Z`} {...paint(TOP)} />
      {on.top === undefined ? null : <g transform={`matrix(10 5 -10 5 ${at(x, y, z + h)})`}>{on.top}</g>}
      {on.left === undefined ? null : <g transform={`matrix(10 5 0 10 ${at(x, y + d, z + h)})`}>{on.left}</g>}
    </g>
  );
  const tube = (x: number, y: number, z: number, r: number, h: number, bands = 0) => {
    const [a, b] = [r * 14.14, r * 7.07];
    const [cx, top, foot] = [X(x, y), Y(x, y, z + h), Y(x, y, z)];
    const arc = (yy: number) => `M${cx - a} ${yy} A${a} ${b} 0 0 0 ${cx + a} ${yy}`;
    return (
      <g>
        <path d={`${arc(foot)} L${cx + a} ${top} L${cx - a} ${top} Z`} {...paint(LEFT)} />
        {lit ? <path d={`M${cx} ${foot + b} A${a} ${b} 0 0 0 ${cx + a} ${foot} L${cx + a} ${top} L${cx} ${top} Z`} fill={RIGHT} opacity={0.55} /> : null}
        {Array.from({ length: bands }, (_, i) => (
          <path key={i} d={arc(foot - ((foot - top) * (i + 1)) / (bands + 1))} fill="none" stroke={lit ? DARK : EDGE} strokeWidth={lit ? 1.8 : 1} />
        ))}
        <ellipse cx={cx} cy={top} rx={a} ry={b} {...paint(TOP)} />
      </g>
    );
  };
  /** A flat shape stood up and given a depth, its face to the lower left. `d`
   *  is in cells, `0 0` its foot, up negative; `on` is drawn on its face. */
  const stand = (x: number, y: number, z: number, d: string, depth: number, on?: ReactNode, face = LEFT) => {
    const steps = Math.ceil(depth * 14);
    const put = (i: number) => `matrix(10 5 0 10 ${at(x, y - depth + (depth * i) / steps, z)})`;
    const copies = Array.from({ length: steps }, (_, i) => i);
    return (
      <g fillRule="evenodd" strokeLinejoin="round">
        {lit ? null : copies.map((i) => <path key={`o${String(i)}`} d={d} transform={put(i)} fill="none" stroke={EDGE} strokeWidth={0.22} />)}
        {copies.map((i) => (
          <path key={i} d={d} transform={put(i)} fill={lit ? RIGHT : 'var(--color-panel)'} stroke={lit ? RIGHT : 'var(--color-panel)'} strokeWidth={0.05} />
        ))}
        <path d={d} transform={put(steps)} fill={lit ? face : GLASS} stroke={lit ? TOP : EDGE} strokeWidth={0.1} />
        <g transform={put(steps)}>{on}</g>
      </g>
    );
  };
  /** A line drawn on a face, in cells. */
  const line = (d: string, w = 0.2, color = PALE) => <path d={d} fill="none" stroke={lit ? color : EDGE} strokeWidth={lit ? w : Math.min(w, 0.13)} strokeLinecap="round" strokeLinejoin="round" />;
  /** A filled shape on a face. */
  const spot = (d: string, color = PALE) => <path d={d} fillRule="evenodd" {...(lit ? { fill: color } : { fill: 'none', stroke: EDGE, strokeWidth: 0.1, strokeLinejoin: 'round' as const })} />;
  /** A line on the deck. */
  const wire = (from: readonly [number, number], to: readonly [number, number], w = 2) => <path d={`M${at(...from)} L${at(...to)}`} stroke={lit ? PALE : EDGE} strokeWidth={lit ? w : 1.2} strokeLinecap="round" fill="none" />;
  const ground = (children: ReactNode) => <g transform="matrix(10 5 -10 5 0 0)">{children}</g>;
  return { box, tube, stand, line, spot, wire, ground };
}
type Kit = ReturnType<typeof kit>;

const disc = (cx: number, cy: number, r: number) => `M${cx - r} ${cy} a${r} ${r} 0 1 0 ${2 * r} 0 a${r} ${r} 0 1 0 ${-2 * r} 0 Z`;
const slab = (w: number, h: number, r = 0.25) => `M${-w / 2 + r} ${-h} H${w / 2 - r} Q${w / 2} ${-h} ${w / 2} ${-h + r} V${-r} Q${w / 2} 0 ${w / 2 - r} 0 H${-w / 2 + r} Q${-w / 2} 0 ${-w / 2} ${-r} V${-h + r} Q${-w / 2} ${-h} ${-w / 2 + r} ${-h} Z`;

const DRAWN = {
  // A certificate, its seal and ribbons.
  certificate: ({ stand, line }) => (
    <>
      {stand(-0.1, 0.2, 0, slab(4.4, 3.5), 0.3, <>{line('M-1.6 -2.75 H0.9', 0.3)}{line('M-1.6 -2 H0.3')}{line('M-1.6 -1.4 H0')}{line('M-1.6 -0.8 H-0.4')}</>)}
      {stand(1.15, 0.75, 0, 'M-0.55 -1.2 L-0.75 0.25 L0 -0.2 L0.75 0.25 L0.55 -1.2 Z', 0.12, undefined, RIGHT)}
      {stand(1.15, 0.95, 0, disc(0, -1.45, 0.95), 0.2, line('M-0.42 -1.45 L-0.1 -1.1 L0.46 -1.82', 0.26, DARK), PALE)}
    </>
  ),
  // A Git branch, brought to a cluster.
  delivery: ({ stand, line, spot, box, ground }) => (
    <>
      {stand(-0.95, -0.75, 0, slab(2.5, 3.4), 0.3, <>{line('M-0.5 -0.75 V-2.6 M-0.5 -1.25 Q0.6 -1.25 0.6 -2.1', 0.24)}{spot(`${disc(-0.5, -0.7, 0.34)} ${disc(-0.5, -2.65, 0.34)} ${disc(0.6, -2.3, 0.34)}`)}</>)}
      {ground(spot('M-2.1 1.1 H-0.6 V0.5 L0.55 1.45 L-0.6 2.4 V1.8 H-2.1 Z'))}
      {box(0.8, 0.55, 0, 1.55, 1.55, 1.7, { left: line('M0.36 0.85 L0.66 1.15 L1.2 0.5', 0.24) })}
    </>
  ),
  // A primary and its replicas.
  replicas: ({ tube, wire }) => (
    <>
      {wire([-0.9, -0.9], [1.75, -0.35], 3)}
      {wire([-0.9, -0.9], [-0.35, 1.75], 3)}
      {tube(-1.05, -1.05, 0, 1.1, 2.9, 2)}
      {tube(1.75, -0.35, 0, 0.62, 1.25, 1)}
      {tube(-0.35, 1.75, 0, 0.62, 1.25, 1)}
    </>
  ),
  // A signpost: the name one way, its address the other.
  signpost: ({ stand, line, box }) => (
    <>
      {box(-0.18, -0.2, 0, 0.36, 0.3, 4)}
      {stand(0, 0.35, 2.35, 'M-1.8 -1.4 H1.5 L2.3 -0.7 L1.5 0 H-1.8 Z', 0.25, <text x={-0.1} y={-0.36} fontSize={1.05} fontWeight={700} textAnchor="middle" {...ink(line)}>www</text>)}
      {stand(0, 0.35, 0.6, 'M1.8 -1.4 H-1.5 L-2.3 -0.7 L-1.5 0 H1.8 Z', 0.25, <text x={0.15} y={-0.38} fontSize={0.95} fontWeight={700} textAnchor="middle" {...ink(line)}>10.0.7</text>, RIGHT)}
    </>
  ),
  // A line of time: a change, then the errors it brought.
  timeline: ({ stand, line, ground, spot }) => (
    <>
      {ground(<>{line('M-2.3 0.9 H1.9', 0.24)}{spot('M1.7 0.35 L2.4 0.9 L1.7 1.45 Z')}</>)}
      {stand(-1.6, 0.5, 0, 'M0 -2.45 L1 -1.7 L0.1 -0.8 V0 H-0.1 V-0.8 L-1 -1.7 Z', 0.2, line('M-0.4 -1.7 H0.4 M0 -2.1 V-1.3', 0.22, DARK), PALE)}
      {stand(-0.1, 0.5, 0, 'M0 -1.8 L0.9 0 H-0.9 Z', 0.25, line('M0 -1.15 V-0.68 M0 -0.32 V-0.31', 0.24))}
      {stand(1.5, 0.5, 0, 'M0 -3 L1.3 0 H-1.3 Z', 0.3, line('M0 -2 V-1.05 M0 -0.48 V-0.47', 0.32))}
    </>
  ),
  // Messages going down three lanes.
  messages: ({ box, line, ground, spot }) => (
    <>
      {ground([-1.15, 1.15].map((y) => <g key={y}>{line(`M-2.2 ${String(y)} H1.7`, 0.2)}{spot(`M1.5 ${String(y - 0.6)} L2.4 ${String(y)} L1.5 ${String(y + 0.6)} Z`)}</g>))}
      {[[-2.2, -1.15], [-0.4, -1.15], [-1.9, 1.15], [-0.1, 1.15]].map(([x = 0, y = 0]) => (
        <g key={`${String(x)} ${String(y)}`}>{box(x, y - 0.4, 0.1, 1.5, 0.8, 1.15, { left: <>{spot('M0.08 0.08 H1.42 V1.07 H0.08 Z')}{line('M0.12 0.14 L0.75 0.68 L1.38 0.14', 0.14, DARK)}</> })}</g>
      ))}
    </>
  ),
  // Three sliders on a desk.
  sliders: ({ stand, line }) => (
    <>
      {stand(0, 0, 0, slab(4.6, 3.7), 0.35, <>{line('M-1.7 -2.95 H1.7 M-1.7 -1.85 H1.7 M-1.7 -0.75 H1.7', 0.24, DARK)}{line('M-1.7 -2.95 H0.7 M-1.7 -1.85 H-0.8 M-1.7 -0.75 H0.1', 0.24)}</>)}
      {stand(0.75, 0.35, 0, disc(0, -2.95, 0.46), 0.35, undefined, PALE)}
      {stand(-0.75, 0.35, 0, disc(0, -1.85, 0.46), 0.35, undefined, PALE)}
      {stand(0.15, 0.35, 0, disc(0, -0.75, 0.46), 0.35, undefined, PALE)}
    </>
  ),
  // A calendar, and the hour.
  calendar: ({ stand, line, spot }) => (
    <>
      {stand(-0.4, -0.2, 0, slab(4, 3.7), 0.35, <>{spot('M-2 -2.75 H2 V-3.45 Q2 -3.7 1.75 -3.7 H-1.75 Q-2 -3.7 -2 -3.45 Z', DARK)}{line('M-1.1 -4 V-3.3 M1.1 -4 V-3.3', 0.26)}{spot([-1.45, -0.55, 0.35].flatMap((x) => [-2.35, -1.5, -0.65].map((y) => `M${String(x)} ${String(y)} h0.5 v0.45 h-0.5 Z`)).join(' '))}</>)}
      {stand(1.15, 0.7, 0, disc(0, -1.3, 1.3), 0.3, <>{line('M0 -2.05 V-1.3 L0.55 -0.95', 0.24, DARK)}</>, PALE)}
    </>
  ),
  // One pod reaches the next; the other way is barred.
  nodes: ({ box, wire, stand, line }) => (
    <>
      {wire([-1.7, 1.2], [0.6, -1.8], 3.4)}
      {wire([-1.7, 1.2], [1.9, 1.5], 3.4)}
      {box(0.1, -2.35, 0, 1.15, 1.15, 1.15)}
      {box(-2.3, 0.6, 0, 1.15, 1.15, 1.15)}
      {box(1.25, 0.85, 0, 1.15, 1.15, 1.15)}
      {stand(0.05, 1.45, 0, disc(0, -0.85, 0.72), 0.18, line('M-0.4 -0.45 L0.4 -1.25', 0.3, DARK), PALE)}
    </>
  ),
  // A pod under a magnifying glass.
  magnifier: ({ box, stand }) => (
    <>
      {box(-1.27, -1.13, 0.5, 1.1, 1.1, 1.1)}
      {stand(0.45, 0.6, 0, 'M1.2 -1.15 L2.15 -0.2 L1.7 0.25 L0.75 -0.7 Z', 0.3)}
      {stand(0.45, 0.6, 0, `${disc(0, -2.25, 1.8)} ${disc(0, -2.25, 1.4)}`, 0.25, undefined, PALE)}
    </>
  ),
  // Memory, at lightning speed.
  memory: ({ box, stand }) => (
    <>
      {[-1.5, -0.75, 0, 0.75, 1.5].map((i) => (
        <g key={i}>
          {box(i - 0.18, 1.7, 0, 0.36, 0.55, 0.3)}
          {box(1.7, i - 0.18, 0, 0.55, 0.36, 0.3)}
        </g>
      ))}
      {box(-1.9, -1.9, 0.15, 3.8, 3.8, 0.75)}
      {stand(0.1, 0.1, 0.9, 'M0.6 -3.6 L-1.6 -1.35 H-0.25 L-0.7 0.1 L1.6 -2.2 H0.2 Z', 0.4, undefined, PALE)}
    </>
  ),
  // A runtime's cup, and its heap going up and down.
  runtime: ({ stand, line, tube }) => (
    <>
      {stand(-0.5, -0.9, 0, slab(4.4, 3.4), 0.3, line('M-1.75 -0.9 L-0.9 -2.6 V-1.3 L0 -2.75 V-1.35 L0.9 -2.75 V-1.6 L1.75 -2.6', 0.24))}
      <path d={`M${X(1.15, 0.95) + 9} ${Y(1.15, 0.95, 1.25)} q9 -1 8 5 q-1 5 -10 4`} fill="none" stroke={EDGE} strokeWidth={2.4} />
      {tube(1.15, 0.95, 0, 0.85, 1.5)}
    </>
  ),
  // A shield.
  shield: ({ stand, line }) => stand(0, 0.2, 0, 'M0 -4.1 Q0.95 -3.4 1.95 -3.4 V-1.9 Q1.95 -0.55 0 0.15 Q-1.95 -0.55 -1.95 -1.9 V-3.4 Q-0.95 -3.4 0 -4.1 Z', 0.45, line('M-0.85 -1.95 L-0.2 -1.25 L0.95 -2.6', 0.38)),
  // A disk, its platter and its arm.
  disk: ({ box, spot, line }) =>
    box(-2.1, -2.1, 0, 4.2, 4.2, 1.1, {
      top: (
        <>
          {spot(disc(1.95, 2.1, 1.55), PALE)}
          {line(disc(1.95, 2.1, 1.05), 0.07, LEFT)}
          {spot(disc(1.95, 2.1, 0.42), DARK)}
          {line('M3.75 3.75 L2.75 2.55', 0.3, DARK)}
          {spot(disc(3.7, 3.7, 0.3), DARK)}
        </>
      ),
      left: line('M0.4 0.55 H2.6', 0.26),
    }),
} satisfies Readonly<Record<string, (k: Kit) => ReactNode>>;

/** The drawings an extension may name as its own. */
export type EmblemName = keyof typeof DRAWN;
export const DRAWINGS = Object.keys(DRAWN) as readonly EmblemName[];

/** Text on a face takes a line's color. */
function ink(line: Kit['line']) {
  const { stroke } = (line('') as { props: { stroke: string } }).props;
  return { fill: stroke };
}

/** An extra that says none, a custom one: a panel of its own figures, their
 *  heights made from its key, so the same extra always draws the same. */
function board(key: string) {
  let hash = 0x811c9dc5;
  for (const char of key) hash = Math.imul(hash ^ (char.codePointAt(0) ?? 0), 0x01000193) >>> 0;
  const bars = [0, 1, 2, 3].map((i) => 0.6 + ((hash >>> (i * 6)) % 7) * 0.28);
  return ({ stand, spot, line }: Kit) => stand(0, 0, 0, slab(4.4, 3.6), 0.35, <>{line('M-1.7 -0.5 H1.7', 0.14)}{spot(bars.map((h, i) => `M${String(-1.5 + i * 0.85)} -0.65 v${String(-h)} h0.5 v${String(h)} Z`).join(' '))}</>);
}

/** Each drawing's own frame, without the plinth, as a `viewBox`
 *  (`measure/extra-cards.spec.ts` checks that nothing sticks out of it). */
const FRAME: Readonly<Record<EmblemName, string>> = {
  certificate: '-26 -48 49 65',
  delivery: '-46 -52 65 76',
  replicas: '-31 -49 62 62',
  signpost: '-28 -47 51 53',
  timeline: '-39 -37 66 58',
  messages: '-41 -33 84 55',
  sliders: '-24 -52 52 65',
  calendar: '-23 -54 46 71',
  nodes: '-42 -24 79 47',
  magnifier: '-21 -47 45 67',
  memory: '-41 -55 82 76',
  runtime: '-19 -55 49 73',
  shield: '-23 -53 46 67',
  disk: '-43 -33 86 55',
};
const BOARD_FRAME = '-23 -50 50 62';

/** What an extra is about, drawn: lit while it is on, an outline while it is
 *  off, grayed where it is on and cannot open. The name beside it says it.
 *  `bare` is for under 40 px: no plinth, the object alone filling the box it
 *  is given, and gray rather than an outline while off, which is unreadable
 *  that small. `level` draws it in a state's color, and not in the blue of what
 *  is no state. */
export function Emblem({ name, of, state = 'on', width = 132, bare = false, level }: { bare?: boolean; level?: Level | undefined; name?: EmblemName | undefined; /** Its key, which makes the drawing of one that names none. */ of: string; state?: 'on' | 'off' | 'unusable'; width?: number }): ReactNode {
  const lit = state !== 'off';
  if (bare) {
    // Every shade of the drawing is mixed from this one color.
    const tint = level === undefined ? undefined : ({ '--color-deck': levelInk(level) } as CSSProperties);
    return (
      <svg style={tint} data-emblem-level={level} aria-hidden="true" viewBox={name === undefined ? BOARD_FRAME : FRAME[name]} className={`size-full ${lit ? '' : 'opacity-60'} ${state === 'on' ? '' : 'grayscale'}`} data-emblem={state} data-emblem-name={name ?? 'made'}>
        {(name === undefined ? board(of) : DRAWN[name])(kit(true))}
      </svg>
    );
  }
  const rim = shade('var(--color-muted)', 30);
  return (
    <svg aria-hidden="true" viewBox="-51 -55 102 84" width={width} height={(width * 84) / 102} className={`max-h-full max-w-full shrink-0 ${state === 'unusable' ? 'opacity-60 grayscale' : ''}`} data-emblem={state} data-emblem-name={name ?? 'made'}>
      <path d={`M${at(-2.45, 2.45)} L${at(2.45, 2.45)} L${at(2.45, -2.45)} l0 2.6 L${X(2.45, 2.45)} ${Y(2.45, 2.45, 0) + 2.6} L${X(-2.45, 2.45)} ${Y(-2.45, 2.45, 0) + 2.6} Z`} fill={shade('var(--color-muted)', 22)} />
      <path d={`M${at(-2.45, -2.45)} L${at(2.45, -2.45)} L${at(2.45, 2.45)} L${at(-2.45, 2.45)} Z`} fill={shade('var(--color-muted)', 12)} stroke={rim} />
      {(name === undefined ? board(of) : DRAWN[name])(kit(lit))}
    </svg>
  );
}
