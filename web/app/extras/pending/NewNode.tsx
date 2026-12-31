import { useState, type ReactNode } from 'react';
import { Breakable, Mark, btnSecondary, smallTouch, type Level } from '@kubetower/ui';

import { ago, type Scaler } from './data';

/** How many reasons are drawn before the button that shows the others. */
export const FEW_REASONS = 4;

const WORD: Readonly<Record<Scaler['state'], { word: string; level: Level }>> = {
  coming: { word: 'Node coming', level: 'busy' },
  chosen: { word: 'Node chosen', level: 'busy' },
  no: { word: 'No new node', level: 'warn' },
  silent: { word: 'New node not decided', level: 'unknown' },
  absent: { word: 'No autoscaler seen', level: 'off' },
  unread: { word: 'Autoscaler not read', level: 'unknown' },
};

/** Whether an autoscaler is bringing a node for this pod, and why not. */
export function NewNode({ scaler, read }: { scaler: Scaler; read: string }): ReactNode {
  const [all, setAll] = useState(false);
  const { word, level } = WORD[scaler.state];
  const reasons = scaler.reasons ?? [];
  const shown = all ? reasons : reasons.slice(0, FEW_REASONS);
  return (
    <section aria-label="New node" data-scaler={scaler.state} className="flex flex-col gap-2 rounded-lg border border-line bg-panel px-3.5 py-3">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <Mark level={level} size={13} />
        <h3 className={`text-sm font-semibold ${scaler.state === 'absent' ? 'text-muted' : ''}`}>{word}</h3>
        {(scaler.targets ?? []).map((t) => (
          <span key={t.name} className="min-w-0 text-xs wrap-anywhere">
            <Breakable text={t.name} />
            {t.to === undefined ? null : (
              <span className="text-muted">
                {' '}
                · {t.from} → {t.to}, max {t.max}
              </span>
            )}
          </span>
        ))}
        {scaler.by === undefined ? null : (
          <span className="ml-auto text-xs text-muted">
            {scaler.by}
            {scaler.at === undefined ? '' : ` · ${ago(scaler.at, read)} ago`}
          </span>
        )}
      </div>
      {shown.length === 0 ? null : (
        <ul className="flex flex-col divide-y divide-line/60 text-xs">
          {shown.map((r, i) => {
            const name = r.pool ?? (r.groups === undefined ? undefined : `${String(r.groups)} ${r.groups === 1 ? 'node group' : 'node groups'}`);
            return (
              <li key={i} className="flex flex-wrap justify-between gap-x-4 gap-y-0.5 py-1.5 first:pt-0 last:pb-0">
                {name === undefined ? null : (
                  <span className="font-medium wrap-anywhere">
                    <Breakable text={name} />
                  </span>
                )}
                <span className="min-w-0 text-muted wrap-anywhere">
                  <Breakable text={r.text} />
                </span>
              </li>
            );
          })}
        </ul>
      )}
      {reasons.length > shown.length ? (
        <button type="button" className={`${btnSecondary} ${smallTouch} self-start`} onClick={() => setAll(true)}>
          {reasons.length - shown.length} more
        </button>
      ) : null}
    </section>
  );
}
