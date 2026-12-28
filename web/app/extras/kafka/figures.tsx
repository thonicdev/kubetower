import type { ReactNode } from 'react';
import { Field, IsoScene, MAX_PLATES, Mark, Pill, deckOf, type Level, type Stack } from '@kubetower/ui';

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
export function diskLevel(b: Broker): Level {
  const share = diskShare(b);
  return share === null || share <= 0.75 ? 'ok' : share > 0.9 ? 'bad' : 'warn';
}

/** Over this many brokers, one cell each, and their cards behind their tab. */
export const TOWERS = 12;

/** A cluster's brokers: ten plates are a broker's whole disk, the lit ones what
 *  is taken. Many of them are one cell each. */
export function Brokers({ state, old, href }: { state: State; old: boolean; href: string }): ReactNode {
  const floor = state.hidden || state.totals.unread > 0 ? '≥ ' : '';
  const many = state.brokers.length > TOWERS;
  return (
    <section aria-label="Brokers" className="@container flex flex-col gap-3 rounded-2xl border border-line bg-panel p-4" data-brokers={state.brokers.length}>
      {state.controller === null || state.brokers.some((b) => b.id === state.controller) ? null : (
        <div className="flex" data-controller={state.controller}>
          <Pill>Controller: node {state.controller}</Pill>
        </div>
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
        <ul className="grid gap-x-4 gap-y-6 @lg:grid-cols-2 @3xl:grid-cols-3">
          {state.brokers.map((b) => (
            <Tower key={b.id} b={b} floor={floor} controller={state.controller === b.id} old={old} />
          ))}
        </ul>
      )}
    </section>
  );
}

function percent(b: Broker): string {
  const share = diskShare(b);
  return share === null ? DASH : `${String(Math.round(share * 100))}%`;
}

const said = (b: Broker) => (!b.registered ? 'Not registered' : podDown(b) ? 'Pod not ready' : b.unread !== undefined ? 'Not read' : `disk ${percent(b)}`);

function Tower({ b, floor, controller, old }: { b: Broker; floor: string; controller: boolean; old: boolean }): ReactNode {
  const share = diskShare(b);
  const level = brokerLevel(b);
  const stack: Stack = { key: String(b.id), gx: 0, gy: 0, level, plates: 10, filled: share === null ? null : share === 0 ? 0 : Math.max(1, Math.round(share * 10)), size: 1 };
  return (
    <li data-broker={b.id} data-level={level} className="flex min-w-0 items-end gap-4">
      <span className="flex w-20 shrink-0 justify-center">
        <IsoScene label={`Broker ${String(b.id)}: ${said(b)}`} stacks={[stack]} decks={[deckOf([stack], b.registered && !podDown(b) ? 'ok' : 'bad', 1.35)]} unit={28} old={old} />
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1 pb-1">
        <BrokerName b={b} controller={controller} />
        <span className="flex items-center gap-2 text-3xl font-semibold tabular-nums">
          {diskLevel(b) === 'ok' || share === null ? null : <Mark level={diskLevel(b)} size={20} />}
          {percent(b)}
        </span>
        <BrokerFacts b={b} floor={floor} />
      </div>
    </li>
  );
}

/** A broker's name, what is wrong with it, its role, its rack and its pod. */
export function BrokerName({ b, controller }: { b: Broker; controller: boolean }): ReactNode {
  return (
    <>
      <span className="flex flex-wrap items-center gap-1.5 text-sm font-semibold">
        Broker {b.id}
        {b.registered ? null : <Pill tone="bad">Not registered</Pill>}
        {b.registered && podDown(b) ? <Pill tone="bad">Pod not ready</Pill> : null}
        {b.unread === undefined || !b.registered ? null : (
          <Pill tone="warn" title={unreadHint(b.unread)}>
            Not read
          </Pill>
        )}
        {controller ? <Pill>Controller</Pill> : null}
        {b.rack === undefined ? null : <Pill neutral="muted">{b.rack}</Pill>}
      </span>
      <span className="truncate text-xs text-muted" title={b.pod} data-pod="">
        {b.pod ?? DASH}
      </span>
    </>
  );
}

export function BrokerFacts({ b, floor }: { b: Broker; floor: string }): ReactNode {
  const part = taken(b);
  return (
    <>
      <span className="text-xs text-muted tabular-nums" title="The disk of its log directories">
        {part === null ? `${b.disk === null ? '' : floor}${bytes(b.disk?.used ?? null)}` : `${bytes(part)} / ${bytes(b.disk?.total ?? null)}`}
      </span>
      <span className="flex flex-wrap gap-x-4 text-xs text-muted">
        <span>
          <span className="text-sm font-medium text-fg tabular-nums">{`${floor}${count(b.leaders)}`}</span> leaders
        </span>
        <span>
          <span className="text-sm font-medium text-fg tabular-nums">{`${floor}${count(b.replicas)}`}</span> replicas
        </span>
      </span>
    </>
  );
}
