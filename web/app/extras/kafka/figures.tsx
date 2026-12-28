import type { ReactNode } from 'react';
import { Field, MAX_PLATES, Mark, ink, type Level } from '@kubetower/ui';

import type { Broker, State, Summary, Topic } from './data';
import { DASH, bytes, count } from './parts';
import { unreadHint } from './states';

/** Kafka's words as the six states every drawing uses, and what is drawn of a
 *  cluster's brokers. */

const HEALTH_LEVEL: Readonly<Record<Summary['health'], Level>> = { ready: 'ok', notReady: 'bad', paused: 'off', unknown: 'unknown' };

/** What a cluster has to say: its health, and a ready one's warnings. */
export const clusterLevel = (s: Summary): Level => (s.health === 'ready' && s.warnings.length > 0 ? 'warn' : HEALTH_LEVEL[s.health]);

/** How many brokers the operator's reason names. Strimzi calls a pod by its
 *  cluster, its pool and its number: any other name is not a broker's. */
function named(s: Summary): number {
  const pools = s.pools.filter((p) => p.roles.includes('broker')).map((p) => p.name);
  const words = new Set((s.reason ?? '').split(/[^a-z0-9.-]+/).map((word) => word.replace(/\.+$/, '')));
  return [...words].filter((word) => pools.some((pool) => word.startsWith(`${s.name}-${pool}-`) && /^\d+$/.test(word.slice(`${s.name}-${pool}-`.length)))).length;
}

/**
 * A plate for each broker, green only where the operator says the cluster is
 * ready. Of one that is not, those its reason names are red, first; nothing is
 * known of the others, and no broker is blamed where none is named.
 */
export function plates(s: Summary): Level[] {
  if (s.brokers === null) return ['unknown'];
  const bad = s.health === 'notReady' ? named(s) : 0;
  const rest: Level = s.health === 'ready' ? 'ok' : s.health === 'paused' ? 'off' : 'unknown';
  // No more than a tower draws: how many there are is written beside it.
  return Array.from({ length: Math.min(s.brokers, MAX_PLATES) }, (_, i) => (i < bad ? 'bad' : rest));
}

export const topicLevel = (t: Topic): Level =>
  t.unread !== undefined ? 'unknown' : t.offline > 0 ? 'bad' : t.under > 0 || t.declared?.ready === false ? 'warn' : 'ok';

/** What is taken of a broker's disk, in bytes; null where it did not say. */
export function taken(b: Broker): number | null {
  const d = b.disk;
  return d === null || d.total === null || d.usable === null ? null : d.total - d.usable;
}

export function diskShare(b: Broker): number | null {
  const [part, total] = [taken(b), b.disk?.total ?? null];
  return part === null || total === null || total <= 0 ? null : part / total;
}

/** Its pod was read, and is not ready. Without a pod, nothing is said of one. */
export const podDown = (b: Broker): boolean => b.pod !== undefined && !b.ready;

export function brokerLevel(b: Broker): Level {
  if (!b.registered || podDown(b)) return 'bad';
  return b.unread !== undefined ? 'unknown' : diskLevel(b);
}

/** The disk alone: a broker may be in trouble with room to spare. */
function diskLevel(b: Broker): Level {
  const share = diskShare(b);
  return share === null || share <= 0.75 ? 'ok' : share > 0.9 ? 'bad' : 'warn';
}

/** How many brokers the operator's reason names. Strimzi calls a pod by its
 *  cluster, its pool and its number: any other name is not a broker's. */
function named(s: Summary): number {
  const pools = s.pools.filter((p) => p.roles.includes('broker')).map((p) => p.name);
  const words = new Set((s.reason ?? '').split(/[^a-z0-9.-]+/).map((word) => word.replace(/\.+$/, '')));
  return [...words].filter((word) => pools.some((pool) => word.startsWith(`${s.name}-${pool}-`) && /^\d+$/.test(word.slice(`${s.name}-${pool}-`.length)))).length;
}

/**
 * A plate for each broker, green only where the operator says the cluster is
 * ready. Of one that is not, those its reason names are red, first; nothing is
 * known of the others, and no broker is blamed where none is named. Once the
 * brokers answer, each is what it said; and where all are fine in a cluster that
 * is not ready, none is green.
 */
export function plates(s: Summary, brokers?: readonly Broker[]): Level[] {
  if (brokers !== undefined && brokers.length > 0) {
    const said = brokers.map(brokerLevel);
    return s.health === 'notReady' && said.every((level) => level === 'ok') ? said.map(() => 'unknown') : said;
  }
  if (s.brokers === null) return ['unknown'];
  const bad = s.health === 'notReady' ? named(s) : 0;
  const rest: Level = s.health === 'ready' ? 'ok' : s.health === 'paused' ? 'off' : 'unknown';
  // No more than a tower draws: how many there are is written beside it.
  return Array.from({ length: Math.min(s.brokers, MAX_PLATES) }, (_, i) => (i < bad ? 'bad' : rest));
}

/** Over this many brokers, one cell each, and their lines behind their tab. */
export const FEW = 6;

/** A cluster's brokers, a line each; many of them are one cell each. */
export function Brokers({ state, old, href }: { state: State; old: boolean; href: string }): ReactNode {
  const many = state.brokers.length > FEW;
  return (
    <section aria-label="Brokers" className={`overflow-hidden rounded-lg border border-line bg-panel ${many ? 'flex flex-col gap-2 p-3' : ''}`} data-brokers={state.brokers.length}>
      {state.controller === null || state.brokers.some((b) => b.id === state.controller) ? null : (
        <p className={`text-xs text-muted ${many ? '' : 'border-b border-line/50 px-3 py-1.5'}`} data-controller={state.controller}>
          Controller: node {state.controller}
        </p>
      )}
      {many ? (
        <Field
          label="Brokers"
          dense
          old={old}
          groups={state.brokers.map((b) => ({
            key: String(b.id),
            label: `Broker ${String(b.id)}`,
            sub: said(b),
            level: brokerLevel(b),
            to: href,
            cells: [{ key: String(b.id), level: brokerLevel(b), title: `Broker ${String(b.id)} · ${said(b)}`, weight: diskShare(b) ?? 0, text: percent(b) }],
          }))}
        />
      ) : (
        <BrokerLines state={state} brokers={state.brokers} old={old} />
      )}
    </section>
  );
}

function percent(b: Broker): string {
  const share = diskShare(b);
  return share === null ? DASH : `${String(Math.round(share * 100))}%`;
}

const said = (b: Broker) => (!b.registered ? 'Not registered' : podDown(b) ? 'Pod not ready' : b.unread !== undefined ? 'Not read' : `disk ${percent(b)}`);

export function BrokerLines({ state, brokers, old }: { state: State; brokers: readonly Broker[]; old: boolean }): ReactNode {
  const floor = state.hidden || state.totals.unread > 0 ? '≥ ' : '';
  return (
    <ul className={`@container divide-y divide-line/50 ${old ? 'opacity-60 grayscale' : ''}`} aria-label="Every broker">
      {brokers.map((b) => (
        <Line key={b.id} b={b} floor={floor} controller={state.controller === b.id} />
      ))}
    </ul>
  );
}

const LINE = 'grid grid-cols-[minmax(0,1fr)_calc(var(--spacing)*24)] items-center gap-x-2 gap-y-0.5 @2xl:gap-x-3 px-3 py-1.5 text-xs text-muted';
const WIDE = '@2xl:grid-cols-[minmax(0,1fr)_calc(var(--spacing)*20)_calc(var(--spacing)*52)_calc(var(--spacing)*32)_calc(var(--spacing)*32)]';

/** One broker: what is wrong with it, its pod, its rack, what it leads and
 *  holds, and its disk. With less room its disk is beside its name. */
function Line({ b, floor, controller }: { b: Broker; floor: string; controller: boolean }): ReactNode {
  const share = diskShare(b);
  const level = brokerLevel(b);
  const part = taken(b);
  return (
    <li data-broker={b.id} data-level={level} className={`${LINE} ${WIDE}`}>
      <span className="flex min-w-0 flex-wrap items-center gap-x-2">
        {level === 'ok' ? null : <Mark level={level} size={12} />}
        <span className="text-sm font-medium text-fg">Broker {b.id}</span>
        {b.registered ? null : <span className="font-semibold text-fg">Not registered</span>}
        {b.registered && podDown(b) ? <span className="font-semibold text-fg">Pod not ready</span> : null}
        {b.unread === undefined || !b.registered ? null : (
          <span className="font-semibold text-fg" title={unreadHint(b.unread)}>
            Not read
          </span>
        )}
        {controller ? <span className="text-fg">controller</span> : null}
        <span className="min-w-0 wrap-anywhere" data-pod="">
          {b.pod ?? DASH}
        </span>
      </span>
      <span className={`min-w-0 wrap-anywhere @max-2xl:order-3 ${b.rack === undefined ? '@max-2xl:hidden' : ''}`}>{b.rack}</span>
      <span className="flex flex-wrap gap-x-2 tabular-nums @max-2xl:order-1">
        <span className="@2xl:w-24">{`${floor}${count(b.leaders)} leaders`}</span>
        <span>{`${floor}${count(b.replicas)} replicas`}</span>
      </span>
      <span className="flex items-center gap-2" title="The disk of its log directories" data-meter={share === null ? 'unknown' : String(Math.round(share * 100))}>
        <span className={`h-1.5 min-w-0 flex-1 overflow-hidden rounded-full ${share === null ? 'border border-dashed border-line' : 'bg-panel-2'}`} aria-hidden="true">
          {share === null ? null : <span className="block h-full rounded-full" style={{ width: `${String(share * 100)}%`, background: ink(diskLevel(b)) }} />}
        </span>
        <span className="w-9 text-right text-fg tabular-nums">{percent(b)}</span>
      </span>
      <span className="text-right text-2xs tabular-nums @max-2xl:order-2">{part === null ? `${b.disk === null ? '' : floor}${bytes(b.disk?.used ?? null)}` : `${bytes(part)} / ${bytes(b.disk?.total ?? null)}`}</span>
    </li>
  );
}
