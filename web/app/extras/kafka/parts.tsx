import { useState, type ReactNode } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { BackArrow, Pill, focusRing, type TileTone } from '@kubetower/ui';

import type { Health, Listener, User, Via } from './data';

export const HEALTH_LABEL: Readonly<Record<Health, string>> = { ready: 'Ready', notReady: 'Not ready', paused: 'Paused', unknown: 'No status' };
export const HEALTH_TONE: Readonly<Record<Health, TileTone>> = { ready: 'ok', notReady: 'bad', paused: 'info', unknown: 'off' };

export const DASH = '—';

export function bytes(n: number | null): string {
  if (n === null) return DASH;
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let v = n;
  let u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u += 1;
  }
  return `${v >= 10 || u === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[u] ?? 'B'}`;
}

export const count = (n: number | null): string => (n === null ? DASH : n.toLocaleString('en-US'));

export function HealthPill({ health, reason }: { health: Health; reason?: string | undefined }): ReactNode {
  return (
    <Pill tone={health === 'ready' ? 'ok' : health === 'notReady' ? 'bad' : undefined} title={reason}>
      {HEALTH_LABEL[health]}
    </Pill>
  );
}

/** Why a listener's credentials are not sent. */
const REFUSED: Readonly<Record<NonNullable<Listener['refused']>, string>> = {
  unencrypted: 'Not encrypted: no credentials are sent',
  unverified: 'No certificate published: no credentials are sent',
  unsupported: 'Authentication not supported',
  reserved: "A port of Kafka's own components",
};

/** How one listener is reached: its name, whether it is encrypted, and what it asks for. */
export function ListenerPill({ listener: l, used }: { listener: Listener; used: boolean }): ReactNode {
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs ${used ? 'border-accent text-fg' : 'border-line text-muted'}`}
      data-listener={l.name}
      data-used={used ? '' : undefined}
      title={used ? 'The listener this page reads through' : l.refused === undefined ? undefined : REFUSED[l.refused]}
    >
      <span className="font-medium">{l.name}</span>
      <span className="tabular-nums">{l.port}</span>
      {l.tls ? <span>TLS</span> : null}
      {l.auth === undefined ? null : <span className="text-warn">{l.auth}</span>}
    </span>
  );
}

/** What there is to say of how an answer came; `named` says as whom too. */
export function ViaPill({ via, named = false }: { via: Via; named?: boolean }): ReactNode {
  return (
    <>
      {named && via.user !== undefined ? (
        <Pill neutral="muted" title={`Read as this KafkaUser, on the listener ${via.listener}`}>
          <span className="break-all" data-as={via.user}>
            {via.user}
          </span>
        </Pill>
      ) : null}
      {!via.tls || via.verified ? null : (
        <Pill tone="warn" title={`The cluster's status publishes no certificate to check the listener ${via.listener} with.`}>
          TLS unverified
        </Pill>
      )}
    </>
  );
}

/** Which KafkaUser the brokers are asked as. Nothing tells which of them the
 *  person may use: a Secret refused is said once it is asked for. */
export function UserPick({ users, value, open, onPick }: { users: readonly User[]; value: string; open: Listener | null; onPick: (user: string) => void }): ReactNode {
  if (users.length === 0 && value === '') return null;
  const listed = users.some((u) => u.name === value);
  return (
    <label className="flex max-w-full items-center gap-2 text-xs text-muted">
      <span className="shrink-0">Read as</span>
      <select className={`min-w-0 rounded-md border border-line bg-panel px-2 py-1 text-xs text-fg pointer-coarse:min-h-11 ${focusRing}`} value={value} onChange={(e) => onPick(e.target.value)} data-user="">
        {open !== null ? <option value="">Nobody ({open.name})</option> : value === '' ? <option value="">KafkaUser</option> : null}
        {value === '' || listed ? null : <option value={value}>{value}</option>}
        {users.map((u) => (
          <option key={u.name} value={u.name}>
            {u.name} ({u.listener}){u.ready ? '' : ', not ready'}
          </option>
        ))}
      </select>
    </label>
  );
}

/** A thin bar, `part` of `whole`; empty when either is unknown. */
export function Bar({ part, whole, tone = 'bg-accent', label }: { part: number | null; whole: number | null; tone?: string; label?: string }): ReactNode {
  const share = part === null || whole === null || whole <= 0 ? 0 : Math.min(1, part / whole);
  return (
    <span className="flex h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-white/5" title={label}>
      <span className={`h-full rounded-full ${tone}`} style={{ width: `${String(share === 0 ? 0 : Math.max(2, share * 100))}%` }} />
    </span>
  );
}

export function Tabs<T extends string>({ tabs, value, onPick, label }: { tabs: readonly { key: T; label: string; count?: number | string | undefined }[]; value: T; onPick: (t: T) => void; label: string }): ReactNode {
  return (
    <div role="tablist" aria-label={label} className="flex overflow-x-auto overflow-y-hidden border-b border-line md:gap-1">
      {tabs.map((t) => (
        <button
          key={t.key}
          type="button"
          role="tab"
          aria-selected={value === t.key}
          data-tab={t.key}
          onClick={() => onPick(t.key)}
          className={`shrink-0 border-b-2 px-2 py-1.5 text-sm whitespace-nowrap md:px-3 ${value === t.key ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg'} ${focusRing}`}
        >
          {t.label} {t.count === undefined ? null : <span className="tabular-nums text-muted">{typeof t.count === 'string' ? t.count : count(t.count)}</span>}
        </button>
      ))}
    </div>
  );
}

/** The step back in this tab when the page was opened from the console, so the
 *  list comes back with its filter; a link when the page was the tab's first. */
export function Back({ to, label }: { to: string; label: string }): ReactNode {
  const navigate = useNavigate();
  const arrival = useLocation().key;
  const [inConsole] = useState(() => {
    const idx: unknown = (window.history.state as { idx?: unknown } | null)?.idx;
    return typeof idx === 'number' ? idx > 0 : arrival !== 'default';
  });
  return inConsole ? <BackArrow onClick={() => void navigate(-1)} data-back="" /> : <BackArrow to={to} label={label} data-back="" />;
}
