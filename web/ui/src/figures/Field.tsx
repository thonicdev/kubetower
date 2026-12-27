import { useRef, type KeyboardEvent, type ReactNode } from 'react';
import { Link } from 'react-router';

import { Mark, MarkShape, ink, rank, shade, type Level } from './level';

export interface FieldCell {
  key: string;
  level: Level;
  title: string;
  /** How much of its color it takes, 0 to 1; 1 by default. */
  weight?: number;
  text?: string;
}

export interface FieldGroup {
  key: string;
  label: string;
  sub?: string;
  level: Level;
  /** Where it leads; without it, a press picks it. */
  to?: string;
  cells: readonly FieldCell[];
}

const hex = (x: number, y: number, r: number): string =>
  Array.from({ length: 6 }, (_, i) => `${(x + r * Math.cos((Math.PI / 3) * i - Math.PI / 2)).toFixed(1)},${(y + r * Math.sin((Math.PI / 3) * i - Math.PI / 2)).toFixed(1)}`).join(' ');

/**
 * A whole population on one surface: a cell each, together by what holds them,
 * the worst first. The cells take the size their number leaves - three are
 * large, a thousand are small - and names go when there is no room for them, or
 * when `dense` asks, except on what is wrong. One stop for Tab, the arrows inside.
 */
export function Field({ groups, picked = '', onPick, label, old = false, dense = false }: { groups: readonly FieldGroup[]; picked?: string; onPick?: (key: string) => void; label: string; old?: boolean; dense?: boolean }): ReactNode {
  const list = useRef<HTMLUListElement>(null);
  const cells = groups.reduce((n, g) => n + g.cells.length, 0);
  const r = cells <= 24 ? 30 : cells <= 60 ? 21 : cells <= 200 ? 13 : 8;
  const named = !dense && groups.length <= 40;
  const sorted = [...groups].sort((a, b) => rank(a.level) - rank(b.level) || a.label.localeCompare(b.label, 'en', { numeric: true }));
  const stop = sorted.some((g) => g.key === picked) ? picked : sorted[0]?.key;
  const onKey = (e: KeyboardEvent<HTMLUListElement>) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    // With a modifier it is the browser's: Alt and Left goes back.
    if (step === undefined || list.current === null || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    const all = [...list.current.querySelectorAll<HTMLElement>('[data-field-group]')];
    all[Math.max(0, Math.min(all.length - 1, all.indexOf(document.activeElement as HTMLElement) + step))]?.focus();
  };
  return (
    <ul ref={list} aria-label={label} onKeyDown={onKey} className={`flex flex-wrap content-start ${named ? 'gap-2' : 'gap-x-1 gap-y-0.5'} ${old ? 'opacity-60 grayscale' : ''}`} data-field={groups.length}>
      {sorted.map((g) => {
        const said = named || (g.level !== 'ok' && g.level !== 'off');
        const cols = g.cells.length <= 4 ? g.cells.length : Math.ceil(Math.sqrt(g.cells.length * 1.6));
        const dx = r * Math.sqrt(3) + 1.5;
        const dy = r * 1.5 + 1.5;
        const rows = Math.ceil(g.cells.length / cols);
        const w = cols * dx + (rows > 1 ? dx / 2 : 0) + 2;
        const h = (rows - 1) * dy + 2 * r + 2;
        const inside = (
          <>
            {said ? (
              <span className="flex w-0 min-w-full items-center gap-1 text-xs font-medium">
                {g.level === 'ok' ? null : <Mark level={g.level} size={11} />}
                <span className="truncate">{g.label}</span>
              </span>
            ) : null}
            <svg viewBox={`0 0 ${w.toFixed(1)} ${h.toFixed(1)}`} width={w} height={h} aria-hidden="true" className={said ? 'min-w-22' : ''} preserveAspectRatio="xMinYMid meet">
              {g.cells.map((c, i) => {
                const row = Math.floor(i / cols);
                const x = (i % cols) * dx + dx / 2 + (row % 2 === 1 ? dx / 2 : 0) + 1;
                const y = row * dy + r + 1;
                const color = ink(c.level);
                const hollow = c.level === 'unknown' || c.level === 'off';
                // Under a figure the color stays below half: past it, the text is no longer read on amber or red.
                const [least, more] = c.level === 'ok' ? [18, 50] : c.text === undefined ? [38, 50] : [20, 30];
                return (
                  <g key={c.key} data-cell={c.key} data-level={c.level}>
                    <title>{c.title}</title>
                    <polygon
                      points={hex(x, y, r)}
                      fill={hollow ? 'transparent' : shade(color, least + more * (c.weight ?? 1))}
                      stroke={hollow ? 'var(--color-muted)' : color}
                      strokeWidth={hollow ? 1 : r > 10 ? 1.5 : 0.75}
                      strokeDasharray={c.level === 'unknown' ? '3 2' : undefined}
                    />
                    {c.level !== 'ok' && r >= 8 ? (
                      <MarkShape level={c.level} x={x} y={c.text !== undefined && r > 18 ? y - r * 0.3 : y} r={r * (r > 18 ? 0.26 : 0.42)} />
                    ) : null}
                    {c.text !== undefined && r > 18 ? (
                      <text x={x} y={c.level === 'ok' ? y + 4 : y + r * 0.45} textAnchor="middle" className="fill-fg text-2xs font-semibold tabular-nums">
                        {c.text}
                      </text>
                    ) : c.text !== undefined && c.level === 'ok' && r > 12 ? (
                      <text x={x} y={y + 4} textAnchor="middle" className="fill-fg text-2xs font-semibold">
                        {c.text}
                      </text>
                    ) : null}
                  </g>
                );
              })}
            </svg>
          </>
        );
        const shared = {
          tabIndex: g.key === stop ? 0 : -1,
          'aria-label': `${g.label}${g.sub === undefined ? '' : `, ${g.sub}`}`,
          title: `${g.label}${g.sub === undefined ? '' : ` · ${g.sub}`}`,
          'data-field-group': g.key,
          'data-level': g.level,
          className: `flex max-w-full flex-col gap-1 rounded-lg border text-left ${said ? 'px-2.5 py-2' : 'p-0.5'} ${picked === g.key ? 'border-accent bg-panel-2' : g.level === 'bad' ? 'border-bad/50 bg-bad/10 hover:bg-bad/15' : 'border-transparent hover:bg-panel-2'} focus-visible:outline-2 focus-visible:outline-accent`,
        };
        return (
          <li key={g.key} className="min-w-0">
            {g.to === undefined ? (
              <button type="button" aria-pressed={picked === g.key} onClick={() => onPick?.(g.key)} {...shared}>
                {inside}
              </button>
            ) : (
              <Link to={g.to} {...shared}>
                {inside}
              </Link>
            )}
          </li>
        );
      })}
    </ul>
  );
}
