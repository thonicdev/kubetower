import { Fragment, type ReactNode } from 'react';
import { useQuery, type UseQueryResult } from '@tanstack/react-query';
import { Link, useLocation, useParams, useSearchParams } from 'react-router';
import {
  FilterBox,
  ListHead,
  Pending,
  Mark,
  Tower,
  Treemap,
  Windowed,
  RefreshButton,
  btnSecondary,
  focusRing,
  focusRingInside,
  pageTitle,
  rank,
  trail,
  useDeclarePageFacts,
  smallTouch,
  useUrlParameter,
  WayBack,
  Tabs,
  tabPanel,
  ViewChoice,
} from '@kubetower/ui';

import { aclsQuery, askedAs, clusterQuery, groupsQuery, listHref, stateQuery, topicHref, useTabRead, type Detail, type State, type Topic } from './data';
import { AclsView } from './AclsView';
import { BrokerLines, Brokers, FEW, clusterLevel, plates, topicLevel } from './figures';
import { GroupsView } from './GroupsView';
import { Bar, DASH, HEALTH_LABEL, ListenerWords, UserPick, ViaPill, bytes, count } from './parts';
import { Notes, Problem, Stale, brokerNotes, cutNote, noteOf, unreadHint } from './states';

/** One Kafka cluster: what Kubernetes says of it, then its topics and brokers
 *  as the brokers say them. */
export function ClusterPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  useDeclarePageFacts(trail({ label: 'Kafka Explorer', to: listHref(cluster) }, { label: namespace }, { label: name }));
  const query = useQuery(clusterQuery(cluster, namespace, name));
  const d = query.data;
  const [picked, setPicked] = useUrlParameter('user');
  const user = d === undefined ? null : askedAs(d, picked);
  const state = useQuery({ ...stateQuery(cluster, namespace, name, user ?? ''), enabled: user !== null });
  return (
    <div className="flex flex-col gap-3 p-4" data-kafka-cluster="" aria-busy={query.isFetching}>
      {/* On a phone the name keeps the drawing's line, and what is said of the cluster has the width under it. */}
      <header className={`flex items-start gap-2.5 ${d === undefined ? '' : 'max-sm:flex-wrap'}`}>
        {/* Here for both, so that the answer does not take it from a person who has just reached it. */}
        <WayBack fallback={listHref(cluster)} />
        {d !== undefined ? (
          <Facts cluster={cluster} detail={d} state={state} user={user} onPick={setPicked} />
        ) : (
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-3 text-xs text-muted">
            <h1 className={pageTitle}>{name}</h1>
            <span className="wrap-anywhere">{namespace}</span>
          </div>
        )}
      </header>
      {d !== undefined ? (
        <Read detail={d} state={state} user={user} cluster={cluster} stale={<Stale query={query} />} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="this Kafka cluster" />
      )}
    </div>
  );
}

/** What the header says beside the way back: the cluster's drawing, its name, how it is, and as whom it is read. */
function Facts({ cluster, detail: d, state, user, onPick }: { cluster: string; detail: Detail; state: UseQueryResult<State>; user: string | null; onPick: (user: string) => void }): ReactNode {
  const s = d.cluster;
  const level = clusterLevel(s);
  const [tab] = useUrlParameter('tab');
  const open = useTabRead((tab === 'acls' ? aclsQuery(cluster, s.namespace, s.name, user ?? '') : groupsQuery(cluster, s.namespace, s.name, undefined, user ?? '')).queryKey);
  const refresh = () => {
    void state.refetch();
    open.again();
  };
  const used = user === null || user === '' ? d.listener?.name : (state.data?.via.listener ?? d.users.find((u) => u.name === user)?.listener);
  return (
    <>
      <Tower plates={plates(s, state.data?.brokers)} old={state.isError} />
      <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3 gap-y-0.5 self-center text-xs text-muted max-sm:contents">
        <div className="contents max-sm:block max-sm:min-w-0 max-sm:grow max-sm:basis-16 max-sm:self-center">
          <h1 className={pageTitle}>{s.name}</h1>
          <span className="wrap-anywhere">{s.namespace}</span>
        </div>
        <div className="contents max-sm:order-last max-sm:flex max-sm:basis-full max-sm:flex-wrap max-sm:items-baseline max-sm:gap-x-3 max-sm:gap-y-0.5" data-cluster-facts="">
          <span className={level === 'ok' ? undefined : 'font-semibold text-fg'} title={s.reason} data-health={s.health}>
            {level === 'ok' ? null : (
              <span className="mr-1.5 inline-block align-middle">
                <Mark level={level} size={12} />
              </span>
            )}
            {HEALTH_LABEL[s.health]}
          </span>
          {s.version === undefined ? null : <span>Kafka {s.version}</span>}
          <div className="contents max-sm:flex max-sm:basis-full max-sm:flex-col max-sm:gap-y-0.5">
            {s.listeners.map((l) => (
              <ListenerWords key={l.name} listener={l} used={l.name === used} />
            ))}
          </div>
          {state.data === undefined ? null : <ViaPill via={state.data.via} />}
          <UserPick users={d.users} value={user ?? ''} open={d.listener} onPick={onPick} />
        </div>
      </div>
      <RefreshButton reading={state.isFetching || open.reading} onRefresh={refresh} disabled={user === null} className="ml-auto" />
    </>
  );
}

function Read({ detail: d, state, user, cluster, stale }: { detail: Detail; state: UseQueryResult<State>; user: string | null; cluster: string; stale: ReactNode }): ReactNode {
  const s = d.cluster;
  return (
    <>
      {stale}
      <Stale query={state} />
      <Notes notes={[s.reason, ...s.warnings, cutNote(s), noteOf('Node pools', d.pools), noteOf('Pods', d.nodeRead), noteOf('KafkaUsers', d.userRead)]} />
      {user === null ? (
        <section className="rounded-lg border border-warn/45 bg-warn/10 px-4 py-3 text-sm font-medium" data-state={d.users.length > 0 ? 'pick-user' : 'no-listener'}>
          {d.users.length > 0 ? 'Pick a KafkaUser.' : d.userRead.state === 'absent' ? 'No listener can be used.' : d.userRead.state === 'read' ? 'No KafkaUser fits a listener.' : 'The KafkaUsers could not be read.'}
        </section>
      ) : state.data !== undefined ? (
        <Contents state={state.data} old={state.isError} cluster={cluster} namespace={s.namespace} name={s.name} user={user} />
      ) : state.isError ? (
        <Problem error={state.error} onRetry={() => void state.refetch()} />
      ) : (
        <Pending what="the brokers" />
      )}
    </>
  );
}

function Contents({ state, old, cluster, namespace, name, user }: { state: State; old: boolean; cluster: string; namespace: string; name: string; user: string }): ReactNode {
  const [tab, setTab] = useUrlParameter('tab');
  const unread = state.brokers.flatMap((b) => (b.unread === undefined ? [] : [{ id: b.id, why: b.unread }]));
  const { totals } = state;
  const topics = totals.topics - totals.internal;
  // A few brokers are a line each above; many are a cell each there, and a line
  // each behind their tab.
  const many = state.brokers.length > FEW;
  const { search } = useLocation();
  const lines = new URLSearchParams(search);
  lines.set('tab', 'brokers');
  const notes = [...brokerNotes(unread), state.brokersCut === true ? `Only ${count(state.brokers.length)} brokers listed` : undefined];
  const open = (many && tab === 'brokers') || tab === 'groups' || tab === 'acls' ? tab : 'topics';
  return (
    <>
      <Notes notes={notes} />
      <Brokers state={state} old={old} href={`?${lines.toString()}`} />
      <Tabs
        id="kafka-cluster"
        label="This Kafka cluster"
        tabs={[
          { key: 'topics', label: 'Topics', count: state.hidden ? `≥ ${count(topics)}` : topics },
          { key: 'groups', label: 'Groups' },
          ...(many ? [{ key: 'brokers' as const, label: 'Brokers', count: state.brokers.length }] : []),
          { key: 'acls', label: 'ACLs' },
        ]}
        value={open}
        onPick={(t) => setTab(t === 'topics' ? '' : t)}
      />
      <div {...tabPanel('kafka-cluster', open)} className="flex min-w-0 flex-col gap-3">
        <Notes
          notes={[
            totals.topics > state.topics.length ? `${count(state.topics.length)} of ${count(totals.topics)} topics listed` : undefined,
            state.hidden && tab !== 'groups' && tab !== 'acls' ? 'An ACL may hide some topics' : undefined,
            noteOf('KafkaTopics', state.declared),
          ]}
        />
        {many && tab === 'brokers' ? (
          <Windowed items={state.brokers}>
            {(shown) => (
              <div className="overflow-hidden rounded-lg border border-line bg-panel">
                <BrokerLines state={state} brokers={shown} old={old} />
              </div>
            )}
          </Windowed>
        ) : tab === 'groups' ? (
          <GroupsView cluster={cluster} namespace={namespace} name={name} user={user} />
        ) : tab === 'acls' ? (
          <AclsView cluster={cluster} namespace={namespace} name={name} user={user} />
        ) : (
          <Topics state={state} old={old} href={(t) => topicHref(cluster, namespace, name, t, user)} />
        )}
      </div>
    </>
  );
}

const SHOWS = ['all', 'offline', 'under', 'unread', 'internal'] as const;
type Show = (typeof SHOWS)[number];

export function shows(t: Topic, f: Show): boolean {
  switch (f) {
    case 'under':
      return t.under > 0;
    case 'offline':
      return t.offline > 0;
    case 'unread':
      return t.unread !== undefined;
    case 'internal':
      return t.internal;
    default:
      return !t.internal;
  }
}

const PARTS = [
  { key: 'offline', level: 'bad', label: 'Offline' },
  { key: 'under', level: 'warn', label: 'Under-replicated' },
  { key: 'unread', level: 'unknown', label: 'Not read' },
  { key: 'internal', level: 'off', label: 'Internal' },
] as const;

/** What a press on the order asks for next. */
const NEXT = { state: 'name', name: 'size', size: '' } as const;

function Topics({ state, old, href }: { state: State; old: boolean; href: (topic: string) => string }): ReactNode {
  const [raw, setShow] = useUrlParameter('show');
  const [filter, setFilter] = useUrlParameter('topic');
  const [sort, setSort] = useUrlParameter('sort');
  const [params, setParams] = useSearchParams();
  const { state: entry } = useLocation();
  const as = params.get('as');
  // One write for both: two in a row would each start from the same address.
  const draw = (k: 'map' | 'list') => {
    const next = new URLSearchParams(params);
    next.delete('as');
    if (k === 'map') {
      next.set('as', k);
      next.delete('sort');
    }
    setParams(next, { replace: true, state: entry });
  };
  const show: Show = (SHOWS as readonly string[]).includes(raw) ? (raw as Show) : 'all';
  const { totals } = state;
  const counts: Readonly<Record<Show, number>> = { all: totals.topics - totals.internal, under: totals.under, offline: totals.offline, unread: totals.unread, internal: totals.internal };
  const order = sort === 'size' || sort === 'name' ? sort : 'state';
  const wanted = filter.trim().toLowerCase();
  const list = state.topics.filter((t) => shows(t, show) && t.name.toLowerCase().includes(wanted));
  // What is wrong comes first, unless another order was asked for: a topic is found by its name in the box beside.
  if (sort === 'size') list.sort((a, b) => (b.bytes ?? -1) - (a.bytes ?? -1));
  else if (sort !== 'name') list.sort((a, b) => rank(topicLevel(a)) - rank(topicLevel(b)));
  // Worth a mark only where the KafkaTopics were all read and some topic has one.
  const marked = state.declared.state === 'read' && state.declared.complete && state.topics.some((t) => t.declared !== undefined);
  // A map of sizes needs one; a link that sorts is a link to the list.
  const sized = list.filter((t) => (t.bytes ?? 0) > 0);
  const listed = as !== 'map' || sort !== '' || sized.length === 0;
  const largest = Math.max(0, ...list.map((t) => t.bytes ?? 0));
  return (
    <>
      <ListHead
        total={counts.all}
        floor={state.hidden}
        noun="topics"
        one="topic"
        picked={show === 'all' ? '' : show}
        onPick={setShow}
        parts={PARTS.map((q) => ({ ...q, count: counts[q.key], floor: totals.unread > 0 && (q.key === 'under' || q.key === 'offline') }))}
      />
      <div className="flex flex-wrap items-center justify-between gap-2 pointer-coarse:gap-y-3">
        <span className="flex items-center gap-2">
          <ViewChoice
            label="Topics as"
            items={[
              { key: 'map' as const, label: 'Map', disabled: sized.length === 0 },
              { key: 'list' as const, label: 'List' },
            ]}
            value={listed ? 'list' : 'map'}
            onPick={draw}
          />
          {listed ? (
            <button type="button" className={`${btnSecondary} ${smallTouch} whitespace-nowrap`} onClick={() => setSort(NEXT[order])} data-sort={order}>
              Sort: {order}
            </button>
          ) : null}
        </span>
        <FilterBox name="topic" value={filter} onChange={setFilter} label="Filter the topics by name" placeholder="Topic" />
      </div>
      {list.length === 0 ? (
        <p className="text-sm text-muted">{state.topics.length > 0 ? 'No match.' : state.hidden ? 'No topic seen.' : 'No topic.'}</p>
      ) : !listed ? (
        <TopicMap list={list} sized={sized} marked={marked} old={old} href={href} onList={() => draw('list')} />
      ) : (
        <Windowed items={list} key={`${show}-${wanted}-${sort}`}>
          {(shown) => (
            <ul className={`overflow-hidden rounded-lg border border-line bg-panel ${old ? 'opacity-60 grayscale' : ''}`} aria-label="Topics">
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
  const level = topicLevel(t);
  const words = wrong(t);
  const plain = t.unread === undefined && t.offline === 0 && t.under === 0 && t.declared?.ready !== false && !undeclared;
  const two = plain ? '' : '@2xl:row-span-2 @4xl:row-span-1';
  return (
    <li className="@container border-b border-line last:border-b-0" data-topic={t.name}>
      <Link
        to={to}
        className={`grid grid-cols-[minmax(0,1fr)_fit-content(60%)] items-center gap-x-4 gap-y-1 px-3 py-1.5 text-sm hover:bg-panel-2 @2xl:grid-cols-[minmax(0,1fr)_6rem_12rem] @4xl:grid-cols-[minmax(0,1fr)_14rem_6rem_12rem] ${focusRingInside}`} // style-allow: columns that line up from one row to the next
      >
        <span className={`truncate font-medium @max-xs:col-span-2 @max-xs:wrap-anywhere @max-xs:whitespace-normal ${plain ? 'col-span-2 @2xl:col-span-1' : ''}`} title={t.name} data-name="">
          {t.name}
        </span>
        <span className={`min-w-0 items-start justify-end gap-1.5 text-xs @max-xs:col-span-2 @max-xs:justify-start @2xl:col-start-1 @2xl:row-start-2 @2xl:justify-start @4xl:col-start-auto @4xl:row-start-auto @4xl:flex ${plain ? 'hidden' : 'flex'}`}>
          {level === 'ok' ? null : (
            <span className="flex h-4 shrink-0 items-center">
              <Mark level={level} size={11} />
            </span>
          )}
          {t.unread === undefined && words.length === 0 ? null : (
            <span className="min-w-0 wrap-anywhere">
              {t.unread === undefined ? null : <span title={unreadHint(t.unread)}>Not read</span>}
              {words.map((word, i) => (
                <Fragment key={word}>
                  {i > 0 || t.unread !== undefined ? ' · ' : ''}
                  <span title={word === NOT_READY && t.declared !== undefined ? `KafkaTopic ${t.declared.name}` : undefined}>{word}</span>
                </Fragment>
              ))}
            </span>
          )}
          {undeclared ? <span className="text-muted">No KafkaTopic</span> : null}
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

/** The most areas a map draws: the largest topics, and every one that has
 *  something to say. The rest is one number, and a press away in the list. */
const AREAS = 80;
const EMPTY = 24;

function TopicMap({ list, sized, marked, old, href, onList }: { list: readonly Topic[]; sized: readonly Topic[]; marked: boolean; old: boolean; href: (topic: string) => string; onList: () => void }): ReactNode {
  const order = [...sized].sort((a, b) => (b.bytes ?? 0) - (a.bytes ?? 0));
  // The worst first before the cut: a small offline topic is not pushed out by larger ones with less to say.
  const loud = order.filter((t) => topicLevel(t) !== 'ok').sort((a, b) => rank(topicLevel(a)) - rank(topicLevel(b)));
  const kept = new Set([...order.slice(0, AREAS), ...loud.slice(0, AREAS)]);
  const drawn = order.filter((t) => kept.has(t));
  const flat = list.filter((t) => (t.bytes ?? 0) === 0).sort((a, b) => rank(topicLevel(a)) - rank(topicLevel(b)));
  const chips = flat.slice(0, EMPTY);
  const more = order.length - drawn.length + (flat.length - chips.length);
  return (
    <div className="flex flex-col gap-3" data-topic-map="">
      <Treemap
        label="Topics by size"
        height={320}
        old={old}
        areas={drawn.map((t) => ({ key: t.name, value: t.bytes ?? 0, level: topicLevel(t), label: t.name, sub: about(t, marked), wrong: wrong(t).join(', '), to: href(t.name) }))}
        onMore={onList}
      />
      {chips.length === 0 && more === 0 ? null : (
        <ul className={`flex flex-wrap gap-1.5 ${old ? 'opacity-60 grayscale' : ''}`} aria-label="Topics with no size">
          {chips.map((t) => (
            <li key={t.name} className="max-w-full" data-topic-flat={t.name}>
              <Link to={href(t.name)} title={about(t, marked)} className={`flex items-center gap-1.5 rounded-md border border-dashed border-line px-2 py-1 text-xs max-sm:flex-wrap max-sm:gap-y-0 hover:bg-panel ${focusRing}`}>
                {topicLevel(t) === 'ok' ? null : <Mark level={topicLevel(t)} size={11} />}
                <span className="truncate">{t.name}</span>
                <span className="shrink-0 text-muted tabular-nums max-sm:min-w-0 max-sm:shrink">{t.unread !== undefined ? 'Not read' : wrong(t).join(', ') || (t.bytes === null ? DASH : 'empty')}</span>
              </Link>
            </li>
          ))}
          {more === 0 ? null : (
            <li>
              <button type="button" onClick={onList} data-more-topics={more} className={btnSecondary}>
                +{count(more)}
              </button>
            </li>
          )}
        </ul>
      )}
    </div>
  );
}

const NOT_READY = 'KafkaTopic not ready';

/** What is wrong with a topic, besides that it was not read. */
function wrong(t: Topic): string[] {
  return [
    ...(t.offline > 0 ? [`${String(t.offline)} offline`] : []),
    ...(t.under > 0 ? [`${String(t.under)} under-replicated`] : []),
    ...(t.declared?.ready === false ? [NOT_READY] : []),
  ];
}

/** What the list says of a topic, on one line. */
function about(t: Topic, marked: boolean): string {
  if (t.unread !== undefined) return [`Not read: ${unreadHint(t.unread)}`, ...wrong(t)].join(' · ');
  return [
    bytes(t.bytes),
    `${String(t.partitions)} × ${String(t.replicas)}`,
    ...wrong(t),
    ...(marked && t.declared === undefined && !t.internal ? ['No KafkaTopic'] : []),
  ].join(' · ');
}
