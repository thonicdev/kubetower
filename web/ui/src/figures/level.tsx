import type { ReactNode } from 'react';

/**
 * The six states a figure draws, and their two readings: a color and a shape.
 * Never the color alone - green and amber are one color to a person who does
 * not see red - so a state that matters always carries its `Mark`.
 */
export type Level = 'bad' | 'warn' | 'busy' | 'unknown' | 'off' | 'ok';

/** Worst first: the order every figure and every list takes. */
export const LEVELS: readonly Level[] = ['bad', 'warn', 'busy', 'unknown', 'off', 'ok'];

export const worst = (levels: readonly Level[]): Level => LEVELS.find((l) => levels.includes(l)) ?? 'unknown';
export const rank = (l: Level): number => LEVELS.indexOf(l);

const VAR: Readonly<Record<Level, string>> = {
  bad: 'var(--color-bad)',
  warn: 'var(--color-warn)',
  busy: 'var(--color-busy)',
  unknown: 'var(--color-muted)',
  off: 'var(--color-muted)',
  ok: 'var(--color-deck)',
};

/** A state said aloud, where only its shape is drawn. */
export const SAID: Readonly<Record<Level, string>> = { bad: 'Failure', warn: 'Attention', busy: 'In progress', unknown: 'Unknown', off: 'Off', ok: 'Fine' };

/** A state's color, for a drawing. What is fine is the logo's blue and not green. */
export const ink = (level: Level): string => VAR[level];

/** The same over an area. What is unknown is hatched: its color is that of what is off. */
export const fill = (level: Level): string =>
  level === 'unknown' ? `repeating-linear-gradient(135deg, ${ink(level)} 0 3px, transparent 3px 6px)` : ink(level);

/** `color` over a surface, opaque: a figure behind it does not show through. */
export const shade = (color: string, share: number, on = 'var(--color-panel)'): string => `color-mix(in srgb, ${color} ${String(share)}%, ${on})`;

/** A state's shape, 16 by 16 around (x, y), for a drawing. */
export function MarkShape({ level, x = 8, y = 8, r = 6 }: { level: Level; x?: number; y?: number; r?: number }): ReactNode {
  const color = ink(level);
  const at = (dx: number, dy: number) => `${String(x + dx * r)},${String(y + dy * r)}`;
  switch (level) {
    case 'bad':
      return (
        <g data-mark="bad">
          <rect x={x - r} y={y - r} width={2 * r} height={2 * r} rx={r * 0.35} fill={color} />
          <path d={`M${at(-0.45, -0.45)} L${at(0.45, 0.45)} M${at(0.45, -0.45)} L${at(-0.45, 0.45)}`} stroke="var(--color-bg)" strokeWidth={r * 0.34} strokeLinecap="round" />
        </g>
      );
    case 'warn':
      return (
        <g data-mark="warn">
          <path d={`M${at(0, -1.05)} L${at(1.1, 0.9)} L${at(-1.1, 0.9)} Z`} fill={color} stroke={color} strokeWidth={r * 0.25} strokeLinejoin="round" />
          <path d={`M${at(0, -0.35)} L${at(0, 0.2)} M${at(0, 0.55)} L${at(0, 0.56)}`} stroke="var(--color-bg)" strokeWidth={r * 0.3} strokeLinecap="round" />
        </g>
      );
    case 'busy':
      return (
        <g data-mark="busy" fill="none" stroke={color} strokeWidth={r * 0.36} strokeLinecap="round">
          <path d={`M${at(0.8, -0.2)} A${String(r * 0.82)} ${String(r * 0.82)} 0 1 0 ${at(0.35, 0.74)}`} />
          <path d={`M${at(0.35, -0.3)} L${at(0.82, -0.12)} L${at(1.05, -0.62)}`} />
        </g>
      );
    case 'off':
      return (
        <g data-mark="off" fill="none" stroke={color} strokeWidth={r * 0.32} strokeLinecap="round">
          <circle cx={x} cy={y} r={r * 0.85} />
          <path d={`M${at(-0.28, -0.32)} L${at(-0.28, 0.32)} M${at(0.28, -0.32)} L${at(0.28, 0.32)}`} />
        </g>
      );
    case 'unknown':
      return <circle data-mark="unknown" cx={x} cy={y} r={r * 0.85} fill="none" stroke={color} strokeWidth={r * 0.32} strokeDasharray={`${String(r * 0.55)} ${String(r * 0.5)}`} />;
    case 'ok':
      return <circle data-mark="ok" cx={x} cy={y} r={r * 0.72} fill={color} />;
  }
}

/** The same shape in a line of text. */
export function Mark({ level, size = 14, label }: { level: Level; size?: number; label?: string }): ReactNode {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} className="shrink-0" {...(label === undefined ? { 'aria-hidden': true } : { role: 'img', 'aria-label': label })}>
      <MarkShape level={level} />
    </svg>
  );
}
