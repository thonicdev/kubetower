import type { ReactNode } from 'react';
import { Failure, btnSecondary, ink, type Level } from '@kubetower/ui';

import { CertManagerProblem, plural, type Band, type Certificate } from './data';

/**
 * The drawings of the Cert Manager page, hand-made: a heat strip and
 * a seal. Every color is a theme token through a utility, every number the
 * server's.
 */

/** A band's fill, written out whole so Tailwind finds each class. */
export const BAND_FILL: Readonly<Record<Band, string>> = {
  expired: 'bg-bad',
  week: 'bg-bad',
  month: 'bg-warn',
  later: 'bg-ok',
  none: 'bg-muted',
};

export const BAND_TEXT: Readonly<Record<Band, string>> = {
  expired: 'text-bad',
  week: 'text-bad',
  month: 'text-warn',
  later: 'text-ok',
  none: 'text-muted',
};

/** A count's weight on the strip: four steps of the same fill. */
const WEIGHT = ['opacity-60', 'opacity-75', 'opacity-90', 'opacity-100'] as const;

/**
 * Where the strip's scale is labeled, by day. The first week is a twelfth of
 * the strip: under 36rem its label would be drawn over Today's, so it leaves.
 */
const MARKS: readonly { day: number; label: string; room?: string }[] = [
  { day: 0, label: 'Today' },
  { day: 7, label: '+7 d', room: 'hidden @xl:inline' },
  { day: 30, label: '+30 d' },
  { day: 60, label: '+60 d' },
  { day: 90, label: '+90 d' },
];

function weight(n: number, most: number): string {
  if (most <= 1) return WEIGHT[3];
  return WEIGHT[Math.min(3, Math.floor(((n - 1) / most) * 4))] ?? WEIGHT[3];
}

function dayFill(day: number): string {
  return day < 7 ? 'bg-bad' : day < 30 ? 'bg-warn' : 'bg-ok';
}

/**
 * The next 90 days, one cell a day, tinted by how many certificates expire on
 * it: red the first week, amber to 30 days, green after. A day nothing expires
 * on is an empty cell, never a zero drawn as a color. A reading, not a
 * control: the counts above it filter.
 */
export function ExpiryStrip({ strip, now }: { strip: readonly number[]; now: string }): ReactNode {
  const most = Math.max(0, ...strip);
  const start = Date.parse(now);
  const total = strip.reduce((a, b) => a + b, 0);
  return (
    <figure data-strip="" className="@container flex min-w-0 flex-col gap-1">
      <figcaption className="text-2xs text-muted">
        Next {String(strip.length)} days · {String(total)}
      </figcaption>
      <div role="list" aria-label="Certificates expiring per day" className="flex h-8 min-w-0 items-stretch gap-px">
        {strip.map((n, day) => {
          const date = Number.isNaN(start) ? '' : new Date(start + day * 86_400_000).toISOString().slice(0, 10);
          const label = `${date === '' ? `day ${String(day)}` : date}: ${n === 0 ? 'nothing expires' : `${plural(n, 'certificate')} expire`}`;
          return (
            <div
              key={day}
              role="listitem"
              title={label}
              aria-label={label}
              data-day={String(day)}
              data-count={String(n)}
              className={`min-w-0 flex-1 rounded-xs ${n === 0 ? 'bg-panel-2' : `${dayFill(day)} ${weight(n, most)}`} ${
                day === 7 || day === 30 ? 'ml-0.5' : ''
              }`}
            />
          );
        })}
      </div>
      <div data-marks="" className="relative h-4 text-2xs text-muted" aria-hidden="true">
        {MARKS.filter((m) => m.day <= strip.length).map((m) => (
          <span
            key={m.day}
            className={`absolute top-0 whitespace-nowrap ${m.room ?? ''} ${m.day === 0 ? '' : m.day === strip.length ? '-translate-x-full' : '-translate-x-1/2'}`}
            style={{ left: `${String((m.day / strip.length) * 100)}%` }}
          >
            {m.label}
          </span>
        ))}
      </div>
    </figure>
  );
}

/** One certificate's state: not ready, ended or in its last week, then in its last month or late to renew. */
export const levelOf = (c: Pick<Certificate, 'ready' | 'band' | 'renewalOverdue'>): Level =>
  c.ready !== 'True' || c.band === 'expired' || c.band === 'week' ? 'bad' : c.renewalOverdue || c.band === 'month' ? 'warn' : c.band === 'none' ? 'unknown' : 'ok';

/**
 * A certificate as a seal: its ring empties with the days left, full at 90 or
 * more. Of one never issued the ring is dashes and nothing is filled.
 */
export function Seal({ days, level }: { days: number | null; level: Level }): ReactNode {
  const r = 8.2;
  const around = 2 * Math.PI * r;
  const share = days === null ? 0 : Math.max(0, Math.min(1, days / BAR_DAYS));
  const color = ink(level);
  return (
    <svg aria-hidden="true" data-seal={level} data-share={share.toFixed(2)} viewBox="0 0 22 26" width={22} height={26} className="shrink-0">
      <path d="M7 17 L5.5 25 L11 22 L16.5 25 L15 17 Z" fill={days === null ? 'none' : color} stroke={color} strokeWidth={days === null ? 1 : 0} opacity={0.55} />
      <circle cx={11} cy={10.5} r={r} fill="var(--color-panel)" stroke="var(--color-line)" strokeWidth={2.6} strokeDasharray={days === null ? '2.5 2' : undefined} />
      {share === 0 ? null : <circle cx={11} cy={10.5} r={r} fill="none" stroke={color} strokeWidth={2.6} strokeDasharray={`${String(share * around)} ${String(around)}`} transform="rotate(-90 11 10.5)" />}
      {level === 'unknown' ? null : (
        <path d={level === 'bad' ? 'M8.3 7.8 L13.7 13.2 M13.7 7.8 L8.3 13.2' : 'M7.8 10.7 L10.2 13 L14.4 8.3'} fill="none" stroke={color} strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" />
      )}
    </svg>
  );
}

/** How far ahead the seal and the bar reach: the strip's 90 days. */
export const BAR_DAYS = 90;

/** A refusal is said as one, a failure as one; the gate's sentence as is. */
export function ProblemNotice({ error, onRetry }: { error: unknown; onRetry?: () => void }): ReactNode {
  if (!(error instanceof CertManagerProblem)) return <Failure error={error} onRetry={onRetry} />;
  const refused = error.refused || error.problem === 'gate';
  return (
    <div role="status" data-problem={error.problem} className="flex flex-col gap-1 rounded-lg border border-line bg-panel-2 p-3 text-sm">
      <p className={`font-medium ${refused ? 'text-warn' : 'text-bad'}`}>{refused ? 'Refused' : 'Could not read'}</p>
      <p title={error.detail}>{error.message}</p>
      {onRetry === undefined || refused ? null : (
        <button type="button" onClick={onRetry} className={`self-start ${btnSecondary}`}>
          Try again
        </button>
      )}
    </div>
  );
}
