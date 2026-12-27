import { useId, useState, type ReactNode } from 'react';
import { HEAD_ROW, ROW, TABLE, bodyCell, btnGhost, focusRing, headCell } from '@kubetower/ui';

import type { Zone } from './data';
import { P99_BAD, P99_WARN, SERVFAIL_BAD, SERVFAIL_WARN, millis, percent, rate, type Tone } from './model';

/** The most rows the table draws: the server's own cap, held here too. */
export const MAX_ZONES = 50;

/** The rows drawn before `+N` unfolds the rest. */
export const SHOWN_ZONES = 10;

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
export function Zones({ zones: sent, leftOut: notSent, failed = '' }: { zones: Zone[]; leftOut: number; failed?: string }): ReactNode {
  const zones = sent.slice(0, MAX_ZONES);
  const leftOut = notSent + sent.length - zones.length;
  const [open, setOpen] = useState(false);
  const body = useId();
  const folded = zones.length - SHOWN_ZONES;
  const drawn = open || folded <= 0 ? zones : zones.slice(0, SHOWN_ZONES);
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
      {failed !== '' ? (
        <p data-state="failed" title={failed} className="text-xs text-warn">
          Failed
        </p>
      ) : zones.length === 0 ? (
        <p className="text-xs text-muted">No zones</p>
      ) : (
        <div className="overflow-x-auto">
          <table className={`${TABLE} w-full`} data-rows={String(zones.length)}>
            <thead>
              <tr className={HEAD_ROW}>
                <th className={headCell()}>Zone</th>
                <th className={`${headCell()} text-right sm:w-28`}>QPS</th>
                <th className={`${headCell()} text-right sm:w-28`}>SERVFAIL</th>
                <th className={`${headCell()} text-right sm:w-28`}>p99</th>
              </tr>
            </thead>
            <tbody id={body}>
              {drawn.map((z) => (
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
        </div>
      )}
      {folded > 0 ? (
        <button
          type="button"
          data-zones-more=""
          aria-expanded={open}
          aria-controls={body}
          title={open ? `Show the first ${String(SHOWN_ZONES)}` : `Show all ${String(zones.length)}`}
          onClick={() => setOpen((o) => !o)}
          className={`mt-1 ${btnGhost} ${focusRing} tabular-nums`}
        >
          {open ? `−${String(folded)}` : `+${String(folded)}`}
        </button>
      ) : null}
    </section>
  );
}
