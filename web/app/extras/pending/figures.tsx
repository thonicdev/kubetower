import type { ReactNode } from 'react';
import { ink, type Level } from '@kubetower/ui';

import type { Category } from './data';

/** The most nodes a drawing of 34 px still tells apart: past it each square stands for several. */
const SQUARES = 12;

/** What a pod waits for, as a level: a refusal asks for somebody, a gate is somebody's choice, and a start is in progress. */
export const levelOf = (c: Category): Level => (c === 'gated' ? 'off' : c === 'starting' ? 'busy' : c === 'other' ? 'unknown' : 'warn');

/**
 * The nodes a reason refused, among all of them: a square each, filled where
 * refused. A reason with no count refused every node.
 */
export function Slots({ refused, total, level }: { refused: number; total: number; level: Level }): ReactNode {
  const n = Math.min(SQUARES, total);
  // One node refused of a thousand is still drawn, and one left of a thousand still is not.
  const hit = refused < 0 || refused >= total ? n : refused === 0 ? 0 : Math.min(Math.max(n - 1, 1), Math.max(1, Math.round((refused / total) * n)));
  return (
    <svg aria-hidden="true" data-slots={`${String(hit)}/${String(n)}`} viewBox="0 0 34 26" width={34} height={26} className="shrink-0">
      {Array.from({ length: n }, (_, i) => {
        const on = i < hit;
        return (
          <rect
            key={i}
            x={1 + (i % 4) * 8.2}
            y={1 + Math.floor(i / 4) * 8.2}
            width={6.6}
            height={6.6}
            rx={1.3}
            fill={on ? ink(level) : 'var(--color-panel-2)'}
            stroke={on ? 'none' : 'var(--color-muted)'}
            strokeWidth={0.8}
          />
        );
      })}
    </svg>
  );
}

/** A pod no node has refused: an outline that waits to be filled. */
export function Outline({ level }: { level: Level }): ReactNode {
  return (
    <svg aria-hidden="true" data-outline={level} viewBox="0 0 34 26" width={34} height={26} className="shrink-0">
      <path d="M17 2 L27 7.5 V18.5 L17 24 L7 18.5 V7.5 Z" fill="none" stroke={ink(level)} strokeWidth={1.8} strokeDasharray="3.4 2.4" />
    </svg>
  );
}
