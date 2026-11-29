import type { ReactNode } from 'react';
import { HEAD_ROW, ROW, TABLE, bodyCell, headCell } from '@kubetower/ui';

import type { Zone } from './data';
import { P99_BAD, P99_WARN, SERVFAIL_BAD, SERVFAIL_WARN, millis, percent, rate, type Tone } from './model';

/** The most rows the table draws: the server's own cap, held here too. */
export const MAX_ZONES = 50;

const TONE_TEXT: Record<Tone, string> = { ok: 'text-ok', warn: 'text-warn', bad: 'text-bad', none: '' };

/** SERVFAIL and p99 coloured at the tiles' thresholds. */
export function zoneTone(key: 'servfail' | 'p99', z: Zone): Tone {
  const value = key === 'servfail' ? z.servfail : z.p99;
  if (value === null) return 'none';
  const [warn, bad] = key === 'servfail' ? [SERVFAIL_WARN, SERVFAIL_BAD] : [P99_WARN, P99_BAD];
  return value > bad ? 'bad' : value > warn ? 'warn' : 'none';
}

/** The tooltip of the Partial line: what was drawn and what was not. */
export function zonesLeftOutTitle(drawn: number, leftOut: number): string {
  return `The ${String(drawn)} busiest zones by QPS are shown; ${String(leftOut)} quieter ${leftOut === 1 ? 'zone is' : 'zones are'} not read.`;
}

/** One row per zone, busiest first, as the server sent them; past MAX_ZONES, Partial and the count left out. */
export function Zones({ zones: sent, leftOut: notSent }: { zones: Zone[]; leftOut: number }): ReactNode {
  const zones = sent.slice(0, MAX_ZONES);
  const leftOut = notSent + sent.length - zones.length;
  return (
    <section aria-label="Zones" data-zones="" className="min-w-0">
      <h2 className="mb-1 flex items-baseline gap-2 text-sm font-medium">
        Zones <span className="text-xs font-normal text-muted">{zones.length + leftOut}</span>
        {leftOut > 0 ? (
          <span data-zones-partial="" title={zonesLeftOutTitle(zones.length, leftOut)} className="text-xs font-normal text-warn">
            Partial · {leftOut} omitted
          </span>
        ) : null}
      </h2>
      {zones.length === 0 ? (
        <p className="text-xs text-muted">No zones</p>
      ) : (
        <table className={`${TABLE} w-full`} data-rows={String(zones.length)}>
          <thead>
            <tr className={HEAD_ROW}>
              <th className={headCell()}>Zone</th>
              <th className={`${headCell()} w-28 text-right`}>QPS</th>
              <th className={`${headCell()} w-28 text-right`}>SERVFAIL</th>
              <th className={`${headCell()} w-28 text-right`}>p99</th>
            </tr>
          </thead>
          <tbody>
            {zones.map((z) => (
              <tr key={z.zone} data-zone={z.zone} className={ROW}>
                <td className={`${bodyCell()} truncate font-mono`} title={z.zone}>
                  {z.zone}
                </td>
                <td className={`${bodyCell()} text-right tabular-nums`}>{rate(z.qps)}</td>
                <td className={`${bodyCell()} text-right tabular-nums ${TONE_TEXT[zoneTone('servfail', z)]}`} data-tone={zoneTone('servfail', z)}>
                  {percent(z.servfail)}
                </td>
                <td className={`${bodyCell()} text-right tabular-nums ${TONE_TEXT[zoneTone('p99', z)]}`} data-tone={zoneTone('p99', z)}>
                  {millis(z.p99)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
