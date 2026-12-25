import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useParams } from 'react-router';
import {
  FilterBox,
  FilterTile,
  Pending,
  Pill,
  Tile,
  TileGrid,
  Windowed,
  btnSecondary,
  focusRingInside,
  trail,
  useDeclarePageFacts,
  useUrlParameter,
} from '@kubetower/ui';

import { askedAs, clusterQuery, listHref, stateQuery, topicHref, type Broker, type Detail, type State, type Topic } from './data';
import { AclsView } from './AclsView';
import { GroupsView } from './GroupsView';
import { Back, Bar, DASH, HealthPill, ListenerPill, Tabs, UserPick, ViaPill, bytes, count } from './parts';
import { Notes, Problem, Stale, brokerNotes, cutNote, noteOf, unreadHint } from './states';

/** One Kafka cluster: what Kubernetes says of it, then its topics and brokers
 *  as the brokers say them. */
export function ClusterPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  useDeclarePageFacts(trail({ label: 'Kafka Explorer', to: listHref(cluster) }, { label: namespace }, { label: name }));
  const query = useQuery(clusterQuery(cluster, namespace, name));
  return (
    <div className="flex flex-col gap-4 p-4" data-kafka-cluster="" aria-busy={query.isFetching}>
      {query.data !== undefined ? (
        <View detail={query.data} cluster={cluster} stale={<Stale query={query} />} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="this Kafka cluster" />
      )}
    </div>
  );
}

function View({ detail: d, cluster, stale }: { detail: Detail; cluster: string; stale: ReactNode }): ReactNode {
  const s = d.cluster;
  const [picked, setPicked] = useUrlParameter('user');
  const user = askedAs(d, picked);
  const state = useQuery({ ...stateQuery(cluster, s.namespace, s.name, user ?? ''), enabled: user !== null });
  const used = user === null || user === '' ? d.listener?.name : (state.data?.via.listener ?? d.users.find((u) => u.name === user)?.listener);
  return (
    <>
      <header className="flex items-start gap-3">
        <Back to={listHref(cluster)} label="Back to Kafka Explorer" />
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h1 className="truncate text-xl font-medium">{s.name}</h1>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted">
            <HealthPill health={s.health} reason={s.reason} />
            {s.version === undefined ? null : <Pill neutral="muted">Kafka {s.version}</Pill>}
            {state.data === undefined ? null : <ViaPill via={state.data.via} />}
            <span>{s.namespace}</span>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {s.listeners.map((l) => (
              <ListenerPill key={l.name} listener={l} used={l.name === used} />
            ))}
          </div>
          <UserPick users={d.users} value={user ?? ''} open={d.listener} onPick={setPicked} />
        </div>
        <button type="button" className={btnSecondary} onClick={() => void state.refetch()} disabled={user === null || state.isFetching} data-refresh="">
          Refresh
        </button>
      </header>
      {stale}
      <Stale query={state} />
      <Notes notes={[s.reason, ...s.warnings, cutNote(s), noteOf('Node pools', d.pools), noteOf('Pods', d.nodeRead), noteOf('KafkaUsers', d.userRead)]} />
      {user === null ? (
        <section className="rounded-lg border border-warn/45 bg-warn/10 px-4 py-3 text-sm font-medium" data-state={d.users.length > 0 ? 'pick-user' : 'no-listener'}>
          {d.users.length > 0 ? 'Pick a KafkaUser.' : d.userRead.state === 'absent' ? 'No listener can be used.' : d.userRead.state === 'read' ? 'No KafkaUser fits a listener.' : 'The KafkaUsers could not be read.'}
        </section>
      ) : state.data !== undefined ? (
        <Contents state={state.data} cluster={cluster} namespace={s.namespace} name={s.name} user={user} />
      ) : state.isError ? (
        <Problem error={state.error} onRetry={() => void state.refetch()} />
      ) : (
        <Pending what="the brokers" />
      )}
    </>
  );
}

function Contents({ state, cluster, namespace, name, user }: { state: State; cluster: string; namespace: string; name: string; user: string }): ReactNode {
  const [tab, setTab] = useUrlParameter('tab');
  const unread = state.brokers.flatMap((b) => (b.unread === undefined ? [] : [{ id: b.id, why: b.unread }]));
  const { totals } = state;
  const topics = totals.topics - totals.internal;
  return (
    <>
      <Tabs
        label="This Kafka cluster"
        tabs={[
          { key: 'topics', label: 'Topics', count: state.hidden ? `≥ ${count(topics)}` : topics },
          { key: 'groups', label: 'Groups' },
          { key: 'brokers', label: 'Brokers', count: state.brokers.length },
          { key: 'acls', label: 'ACLs' },
        ]}
        value={tab === 'brokers' || tab === 'groups' || tab === 'acls' ? tab : 'topics'}
        onPick={(t) => setTab(t === 'topics' ? '' : t)}
      />
      <Notes
        notes={[
          ...brokerNotes(unread),
          state.brokersCut === true ? `Only ${count(state.brokers.length)} brokers listed` : undefined,
          totals.topics > state.topics.length ? `${count(state.topics.length)} of ${count(totals.topics)} topics listed` : undefined,
          state.hidden && tab !== 'groups' && tab !== 'acls' ? 'An ACL may hide some topics' : undefined,
          noteOf('KafkaTopics', state.declared),
        ]}
      />
      {tab === 'brokers' ? (
        <Brokers state={state} />
      ) : tab === 'groups' ? (
        <GroupsView cluster={cluster} namespace={namespace} name={name} user={user} />
      ) : tab === 'acls' ? (
        <AclsView cluster={cluster} namespace={namespace} name={name} user={user} />
      ) : (
        <Topics state={state} href={(t) => topicHref(cluster, namespace, name, t, user)} />
      )}
    </>
  );
}

const SHOWS = ['all', 'under', 'offline', 'internal'] as const;
type Show = (typeof SHOWS)[number];

export function shows(t: Topic, f: Show): boolean {
  switch (f) {
    case 'under':
      return t.under > 0;
    case 'offline':
      return t.offline > 0;
    case 'internal':
      return t.internal;
    default:
      return !t.internal;
  }
}

function Topics({ state, href }: { state: State; href: (topic: string) => string }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const [filter, setFilter] = useUrlParameter('topic');
  const [sort, setSort] = useUrlParameter('sort');
  const show: Show = (SHOWS as readonly string[]).includes(raw) ? (raw as Show) : 'all';
  const { totals } = state;
  const counts: Readonly<Record<Show, number>> = { all: totals.topics - totals.internal, under: totals.under, offline: totals.offline, internal: totals.internal };
  const tile = (f: Show, label: string, tone: 'warn' | 'bad' | undefined) => {
    const n = counts[f];
    const floor = state.hidden || (totals.unread > 0 && (f === 'under' || f === 'offline')) ? '≥ ' : '';
    return (
      <FilterTile key={f} data-filter={f} count={`${floor}${String(n)}`} label={label} tone={n === 0 ? undefined : tone} pressed={show === f} onClick={() => setShow(f === 'all' || f === show ? '' : f)} />
    );
  };
  const wanted = filter.trim().toLowerCase();
  const list = state.topics.filter((t) => shows(t, show) && t.name.toLowerCase().includes(wanted));
  if (sort === 'size') list.sort((a, b) => (b.bytes ?? -1) - (a.bytes ?? -1));
  // Worth a mark only where the KafkaTopics were all read and some topic has one.
  const marked = state.declared.state === 'read' && state.declared.complete && state.topics.some((t) => t.declared !== undefined);
  const largest = Math.max(0, ...list.map((t) => t.bytes ?? 0));
  return (
    <>
      <TileGrid density="compact" label="Filter the topics">
        {tile('all', 'Topics', undefined)}
        {tile('under', 'Under-replicated', 'warn')}
        {tile('offline', 'Offline', 'bad')}
        {tile('internal', 'Internal', undefined)}
      </TileGrid>
      <div className="flex items-center justify-between gap-2">
        <button type="button" className={`${btnSecondary} whitespace-nowrap`} aria-pressed={sort === 'size'} onClick={() => setSort(sort === 'size' ? '' : 'size')} data-sort="">
          Sort: {sort === 'size' ? 'size' : 'name'}
        </button>
        <FilterBox name="topic" value={filter} onChange={setFilter} label="Filter the topics by name" placeholder="Topic" />
      </div>
      {list.length === 0 ? (
        <p className="text-sm text-muted">{state.topics.length > 0 ? 'No match.' : state.hidden ? 'No topic seen.' : 'No topic.'}</p>
      ) : (
        <Windowed items={list} key={`${show}-${wanted}-${sort}`}>
          {(shown) => (
            <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Topics">
              {shown.map((t) => (
                <TopicRow key={t.name} t={t} to={href(t.name)} largest={largest} marked={marked} />
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

/** One line where the row has room for it, as `GroupRow` does. With less, what
 *  is wrong with the topic goes under its name. */
function TopicRow({ t, to, largest, marked }: { t: Topic; to: string; largest: number; marked: boolean }): ReactNode {
  const undeclared = marked && t.declared === undefined && !t.internal;
  const plain = t.unread === undefined && t.offline === 0 && t.under === 0 && t.declared?.ready !== false && !undeclared;
  const two = plain ? '' : '@2xl:row-span-2 @4xl:row-span-1';
  return (
    <li className="@container border-b border-line last:border-b-0" data-topic={t.name}>
      <Link
        to={to}
        className={`grid grid-cols-[minmax(0,1fr)_fit-content(60%)] items-center gap-x-4 gap-y-1.5 px-3 py-2.5 text-sm hover:bg-panel-2 @2xl:grid-cols-[minmax(0,1fr)_6rem_12rem] @4xl:grid-cols-[minmax(0,1fr)_14rem_6rem_12rem] ${focusRingInside}`} // style-allow: columns that line up from one row to the next
      >
        <span className={`truncate font-medium ${plain ? 'col-span-2 @2xl:col-span-1' : ''}`} title={t.name} data-name="">
          {t.name}
        </span>
        <span className={`flex-wrap justify-end gap-1 @2xl:col-start-1 @2xl:row-start-2 @2xl:justify-start @4xl:col-start-auto @4xl:row-start-auto @4xl:flex ${plain ? 'hidden' : 'flex'}`}>
          {t.unread === undefined ? null : (
            <Pill tone="warn" title={unreadHint(t.unread)}>
              Not read
            </Pill>
          )}
          {t.offline > 0 ? <Pill tone="bad">{t.offline} offline</Pill> : null}
          {t.under > 0 ? <Pill tone="warn">{t.under} under-replicated</Pill> : null}
          {t.declared?.ready === false ? (
            <Pill tone="warn" title={`KafkaTopic ${t.declared.name}`}>
              KafkaTopic not ready
            </Pill>
          ) : null}
          {undeclared ? <Pill neutral="muted">No KafkaTopic</Pill> : null}
        </span>
        <span className={`text-xs text-muted tabular-nums ${two}`} title={t.unread === undefined ? `${String(t.partitions)} partitions, ${String(t.replicas)} replicas each` : undefined}>
          {t.unread === undefined ? `${String(t.partitions)} × ${String(t.replicas)}` : DASH}
        </span>
        <span className={`flex w-36 items-center gap-2 justify-self-end @2xl:w-auto @2xl:justify-self-stretch ${two}`} title={t.disk === null ? 'Not given by every broker that holds it' : `${bytes(t.disk)} with its replicas`}>
          <Bar part={t.bytes} whole={largest} />
          <span className="w-16 text-right text-xs tabular-nums">{bytes(t.bytes)}</span>
        </span>
      </Link>
    </li>
  );
}

function Brokers({ state }: { state: State }): ReactNode {
  return (
    <>
      {state.controller === null || state.brokers.some((b) => b.id === state.controller) ? null : (
        <div className="flex" data-controller={state.controller}>
          <Pill>Controller: node {state.controller}</Pill>
        </div>
      )}
      <TileGrid label="Brokers">
        {state.brokers.map((b) => (
          <BrokerCard key={b.id} b={b} floor={state.hidden || state.totals.unread > 0 ? '≥ ' : ''} controller={state.controller === b.id} />
        ))}
      </TileGrid>
    </>
  );
}

function BrokerCard({ b, floor, controller }: { b: Broker; floor: string; controller: boolean }): ReactNode {
  const disk = b.disk;
  const taken = disk === null || disk.total === null || disk.usable === null ? null : disk.total - disk.usable;
  const share = taken === null || disk?.total === null || disk === null ? 0 : taken / disk.total;
  return (
    <Tile
      data-broker={b.id}
      title={`Broker ${String(b.id)}`}
      tone={!b.registered ? 'bad' : b.unread !== undefined ? 'warn' : 'ok'}
      badges={
        <>
          {b.registered ? null : <Pill tone="bad">Not registered</Pill>}
          {b.unread === undefined || !b.registered ? null : (
            <Pill tone="warn" title={unreadHint(b.unread)}>
              Not read
            </Pill>
          )}
          {controller ? <Pill>Controller</Pill> : null}
          {b.rack === undefined ? null : <Pill neutral="muted">{b.rack}</Pill>}
        </>
      }
      detail={b.pod ?? DASH}
    >
      <div className="flex flex-col gap-2 text-xs text-muted">
        <div className="flex items-center gap-2" title="The disk of its log directories">
          <Bar part={taken} whole={disk?.total ?? null} tone={share > 0.9 ? 'bg-bad' : share > 0.75 ? 'bg-warn' : 'bg-accent'} />
          <span className="tabular-nums">
            {taken === null ? `${disk === null ? '' : floor}${bytes(disk?.used ?? null)}` : `${bytes(taken)} / ${bytes(disk?.total ?? null)}`}
          </span>
        </div>
        <div className="flex gap-4">
          <span>
            <span className="text-sm font-medium text-fg tabular-nums">{`${floor}${count(b.leaders)}`}</span> leaders
          </span>
          <span>
            <span className="text-sm font-medium text-fg tabular-nums">{`${floor}${count(b.replicas)}`}</span> replicas
          </span>
        </div>
      </div>
    </Tile>
  );
}
