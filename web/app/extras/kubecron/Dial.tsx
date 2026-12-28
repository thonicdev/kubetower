import type { ReactNode } from 'react';
import { ink } from '@kubetower/ui';

import type { CronJob } from './data';

const R = 10;
const AROUND = 2 * Math.PI * R;

/**
 * A CronJob as a clock: its hands at the next firing, in the reader's own time,
 * and its rim the share of its runs that failed. The rim is green for the runs
 * that succeeded and nothing else: it is dashes where no collector counted
 * them or nothing ran, red all around where a firing was missed, and gray under
 * a pause while suspended.
 */
export function Dial({ cronJob: r }: { cronJob: Pick<CronJob, 'verdict' | 'suspended' | 'nextAt' | 'history'> }): ReactNode {
  const h = r.history;
  const counted = h !== undefined && h.runs > 0;
  const rim = r.suspended ? 'off' : r.verdict === 'missed' ? 'bad' : !counted || r.verdict === 'unknown' ? 'unknown' : 'ok';
  // A share too small to see is drawn as the smallest one that is.
  const share = !counted || h.failed <= 0 || rim === 'bad' || rim === 'off' ? 0 : Math.max(0.08, Math.min(1, h.failed / h.runs));
  const next = r.nextAt === undefined ? undefined : new Date(r.nextAt);
  const minutes = next?.getMinutes() ?? 0;
  const hours = (next?.getHours() ?? 0) % 12;
  return (
    <svg aria-hidden="true" data-dial={rim} data-share={share === 0 ? undefined : share.toFixed(2)} viewBox="0 0 28 28" width={26} height={26} className="shrink-0">
      <circle cx={14} cy={14} r={R} fill="none" stroke={ink(rim)} strokeWidth={3} strokeDasharray={rim === 'unknown' ? '3 2.4' : undefined} opacity={r.suspended ? 0.6 : 1} />
      {share === 0 ? null : (
        <circle cx={14} cy={14} r={R} fill="none" stroke={ink(h?.failing === true ? 'bad' : 'warn')} strokeWidth={3} strokeDasharray={`${String(share * AROUND)} ${String(AROUND)}`} transform="rotate(-90 14 14)" />
      )}
      {r.suspended ? (
        <path d="M11.8 10.5 V17.5 M16.2 10.5 V17.5" stroke="var(--color-muted)" strokeWidth={2.2} strokeLinecap="round" />
      ) : next === undefined ? null : (
        <g stroke="var(--color-fg)" strokeLinecap="round">
          <path d="M14 14 V9.8" strokeWidth={2} transform={`rotate(${String(hours * 30 + minutes / 2)} 14 14)`} />
          <path d="M14 14 V7.6" strokeWidth={1.2} transform={`rotate(${String(minutes * 6)} 14 14)`} />
        </g>
      )}
    </svg>
  );
}
