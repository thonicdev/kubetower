import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { Breakable, FilterBox, Pending, Pill, WayBack, Windowed, RefreshButton, pageTitle, trail, useDeclarePageFacts, useUrlParameter, Tabs, tabPanel } from '@kubetower/ui';

import { as, clusterHref, groupsQuery, listHref, topicQuery, useTabRead, type Config, type Partition, type TopicDetail } from './data';
import { GroupsView } from './GroupsView';
import { Messages } from './Messages';
import { Bar, DASH, ViaPill, bytes, count } from './parts';
import { Notes, Problem, Stale, brokerNotes, unreadHint } from './states';

/** One topic: where its partitions live, what they hold, and its settings. */
export function TopicPage(): ReactNode {
  const { cluster = '', namespace = '', name = '', topic = '' } = useParams<{ cluster: string; namespace: string; name: string; topic: string }>();
  const [user] = useUrlParameter('user');
  const up = as(clusterHref(cluster, namespace, name), user);
  useDeclarePageFacts(trail({ label: 'Kafka Explorer', to: listHref(cluster) }, { label: name, to: up }, { label: topic }));
  const query = useQuery(topicQuery(cluster, namespace, name, topic, user));
  const groups = useTabRead(groupsQuery(cluster, namespace, name, topic, user).queryKey);
  const refresh = () => {
    void query.refetch();
    groups.again();
  };
  const d = query.data;
  return (
    <div className="flex flex-col gap-4 p-4" data-kafka-topic="" aria-busy={query.isFetching}>
      <header className="flex items-start gap-3">
        <WayBack fallback={up} />
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h1 className={pageTitle}>
            <Breakable text={topic} />
          </h1>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted">
            {d === undefined ? null : <ViaPill via={d.via} named />}
            {d?.internal === true ? <Pill neutral="muted">Internal</Pill> : null}
            <span>
              {namespace}/{name}
            </span>
          </div>
        </div>
        <RefreshButton reading={query.isFetching || groups.reading} onRefresh={refresh} />
      </header>
      <Stale query={query} />
      {d !== undefined ? <View d={d} cluster={cluster} namespace={namespace} name={name} user={user} /> : query.isError ? <Problem error={query.error} onRetry={() => void query.refetch()} /> : <Pending what="this topic" />}
    </div>
  );
}

function View({ d, cluster, namespace, name, user }: { d: TopicDetail; cluster: string; namespace: string; name: string; user: string }): ReactNode {
  const [raw, setTab] = useUrlParameter('tab');
  const tab = raw === 'config' || raw === 'groups' || (raw === 'messages' && !d.internal) ? raw : 'partitions';
  return (
    <>
      <Tabs
        id="kafka-topic"
        label="This topic"
        tabs={[
          { key: 'partitions' as const, label: 'Partitions', count: d.partitionCount },
          ...(d.internal ? [] : [{ key: 'messages' as const, label: 'Messages' }]),
          { key: 'groups' as const, label: 'Groups' },
          { key: 'config' as const, label: 'Configuration', count: d.config.filter((c) => c.own).length },
        ]}
        value={tab}
        onPick={(t) => setTab(t === 'partitions' ? '' : t)}
      />
      <div {...tabPanel('kafka-topic', tab)} className="flex min-w-0 flex-col gap-4">
        {tab === 'config' ? (
          <Settings d={d} />
        ) : tab === 'groups' ? (
          <GroupsView cluster={cluster} namespace={namespace} name={name} topic={d.name} user={user} />
        ) : tab === 'messages' ? (
          <Messages key={`${cluster}/${namespace}/${name}/${d.name}/${user}`} cluster={cluster} namespace={namespace} name={name} topic={d.name} user={user} partitions={d.partitions.map((p) => p.id)} />
        ) : (
          <Partitions d={d} />
        )}
      </div>
    </>
  );
}

function Partitions({ d }: { d: TopicDetail }): ReactNode {
  const brokers = [...new Set(d.partitions.flatMap((p) => p.replicas))].sort((a, b) => a - b);
  const largest = Math.max(0, ...d.partitions.map((p) => p.bytes ?? 0));
  return (
    <>
      <Notes
        notes={[
          ...brokerNotes(Object.entries(d.unread).map(([id, why]) => ({ id, why }))),
          d.partitionCount > d.partitions.length ? `${count(d.partitions.length)} of ${count(d.partitionCount)} partitions` : undefined,
        ]}
      />
      <Windowed items={d.partitions}>
        {(shown) => (
          <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Partitions">
            {shown.map((p) => (
              <PartitionRow key={p.id} p={p} brokers={brokers} largest={largest} />
            ))}
          </ul>
        )}
      </Windowed>
    </>
  );
}

function PartitionRow({ p, brokers, largest }: { p: Partition; brokers: readonly number[]; largest: number }): ReactNode {
  return (
    <li
      className="grid grid-cols-[2.5rem_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 border-b border-line px-3 py-2 text-sm last:border-b-0 md:grid-cols-[3rem_minmax(0,1fr)_16rem_12rem]" // style-allow: columns that line up from one row to the next
      data-partition={p.id}
    >
      <span className="font-medium tabular-nums">{p.id}</span>
      <span className="flex flex-wrap items-center gap-1">
        {brokers.map((id) => (
          <Replica key={id} id={id} p={p} />
        ))}
        {p.leader === null ? <Pill tone="bad">Offline</Pill> : null}
      </span>
      <span className="text-right text-xs tabular-nums md:text-left" title="Offsets: the first kept, the next to be written">
        {count(p.begin)} <span className="text-muted">→</span> {count(p.end)}
      </span>
      <span className="col-span-3 flex items-center gap-2 md:col-span-1" title="One copy on disk">
        <Bar part={p.bytes} whole={largest} />
        <span className="w-16 text-right text-xs tabular-nums">{bytes(p.bytes)}</span>
      </span>
    </li>
  );
}

/** One broker's copy of a partition: the leader filled, a follower outlined, one not in sync in amber. */
function Replica({ id, p }: { id: number; p: Partition }): ReactNode {
  if (!p.replicas.includes(id)) return <span className="size-6" aria-hidden="true" />;
  const state = p.leader === id ? 'leader' : p.inSync.includes(id) ? 'in sync' : 'not in sync';
  const look = state === 'leader' ? 'border-accent bg-accent/25 text-fg' : state === 'in sync' ? 'border-line text-muted' : 'border-warn/60 bg-warn/10 text-warn';
  return (
    <span className={`flex size-6 items-center justify-center rounded border text-xs tabular-nums ${look}`} title={`Broker ${String(id)}: ${state}`} data-replica={state}>
      {id}
    </span>
  );
}

function Settings({ d }: { d: TopicDetail }): ReactNode {
  const [filter, setFilter] = useUrlParameter('setting');
  if (d.configUnread !== undefined) return <Notes notes={[unreadHint(d.configUnread)]} />;
  const wanted = filter.trim().toLowerCase();
  const list = d.config.filter((c) => c.name.toLowerCase().includes(wanted));
  return (
    <>
      <Notes notes={[d.configCount > d.config.length ? `${count(d.config.length)} of ${count(d.configCount)} settings` : undefined]} />
      <div className="flex justify-end">
        <FilterBox name="setting" value={filter} onChange={setFilter} label="Filter the settings by name" placeholder="Setting" />
      </div>
      {list.length === 0 ? (
        <p className="text-sm text-muted">No match.</p>
      ) : (
        <dl className="overflow-hidden rounded-lg border border-line bg-panel text-sm">
          {list.map((c) => (
            <Setting key={c.name} c={c} />
          ))}
        </dl>
      )}
    </>
  );
}

function Setting({ c }: { c: Config }): ReactNode {
  return (
    <div
      className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-0.5 border-b border-line px-3 py-2 last:border-b-0 md:grid-cols-[20rem_minmax(0,1fr)_auto]" // style-allow: columns that line up from one row to the next
      data-setting={c.name}
    >
      <dt className={`wrap-anywhere ${c.own ? 'font-medium' : 'text-muted'}`}>
        <Breakable text={c.name} />
      </dt>
      <dd className="order-3 col-span-2 font-mono text-xs break-all md:order-none md:col-span-1">
        {c.sensitive ? <Pill neutral="muted">Hidden</Pill> : c.value === null || c.value === '' ? <span className="text-muted">{DASH}</span> : c.value}
        {c.cut === true ? <Pill tone="warn">Cut</Pill> : null}
      </dd>
      <dd>{c.own ? <Pill title="Set on this topic">Topic</Pill> : <span className="text-xs text-muted">{originOf(c.source)}</span>}</dd>
    </div>
  );
}

/** Where a setting the topic does not have comes from: a broker's own
 *  configuration, or Kafka's default. */
function originOf(source: string): string {
  if (source === 'DEFAULT_CONFIG') return 'default';
  return source.includes('BROKER') ? 'broker' : DASH;
}
