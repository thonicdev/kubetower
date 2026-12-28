import type { ReactNode } from 'react';
import { ink, rank, type Level } from '@kubetower/ui';

import type { Deployment, Health, PodNode } from './data';

export const HEALTH_LEVEL: Readonly<Record<Health, Level>> = { healthy: 'ok', degraded: 'warn', down: 'bad', unknown: 'unknown' };
const NODE_LEVEL: Readonly<Record<PodNode['state'], Level>> = { ready: 'ok', notready: 'bad', unknown: 'unknown' };

/** The modules a drawing of 36 px still tells apart. */
const MAX_MODULES = 3;

/** What each server pod said, the primary first. Of a deployment in trouble
 *  whose pods are all said to be ready, none is drawn in green. */
export function modules(d: Deployment): Level[] {
  const said = [...d.nodes].sort((a, b) => Number(b.role === 'primary') - Number(a.role === 'primary')).map((n) => NODE_LEVEL[n.state]);
  return d.health !== 'healthy' && said.every((level) => level === 'ok') ? said.map(() => 'unknown') : said;
}

/**
 * Redis holds its data in memory: a memory module for each server pod, the
 * first at the top. Of more than it can hold, the first stays and those in the
 * worst state are drawn. An outline where nothing is known, or nothing is there.
 */
export function Modules({ levels, old = false }: { levels: readonly Level[]; old?: boolean }): ReactNode {
  const [first = 'unknown', ...others] = levels;
  const shown = [first, ...[...others].sort((a, b) => rank(a) - rank(b)).slice(0, MAX_MODULES - 1)];
  const high = shown.length === 1 ? 14 : shown.length === 2 ? 12 : 9;
  const top = (32 - (shown.length * high + (shown.length - 1) * 2)) / 2;
  return (
    <svg aria-hidden="true" data-modules={levels.length} viewBox="0 0 36 32" width={36} height={32} className={`shrink-0 ${old ? 'opacity-60 grayscale' : ''}`}>
      {shown.map((level, i) => {
        const y = top + i * (high + 2);
        const board = `M2 ${String(y)} H34 V${String(y + high - 2.5)} H20 V${String(y + high - 4)} H17 V${String(y + high - 2.5)} H2 Z`;
        return (
          <g key={y} data-module={level}>
            {level === 'unknown' ? (
              <path d={board} fill="none" stroke={ink(level)} strokeWidth={1.2} strokeDasharray="3 2" />
            ) : (
              <>
                <path d={board} fill={ink(level)} />
                {[5, 12.5, 20, 27.5].map((x) => (
                  <rect key={x} x={x} y={y + 1.8} width={4.2} height={Math.max(2.5, high - 6.8)} rx={0.6} fill="var(--color-panel)" opacity={0.72} />
                ))}
                <path d={`M4 ${String(y + high - 1)} H32`} stroke={ink(level)} strokeWidth={1.4} strokeDasharray="1.5 1.3" />
              </>
            )}
          </g>
        );
      })}
    </svg>
  );
}
