import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useParams } from 'react-router';
import { Pending, Pill, WayBack, Windowed, RefreshButton, focusRing, pageTitle, trail, useDeclarePageFacts, useUrlParameter, Tabs, tabPanel } from '@kubetower/ui';

import { as, clusterHref, groupQuery, listHref, topicHref, type GroupDetail, type GroupPartition, type Member } from './data';
import { Lag, StatePill } from './GroupsView';
import { Bar, DASH, ViaPill, count } from './parts';
import { Notes, Problem, Stale, brokerNotes } from './states';

/** One consumer group: how far behind it is on each partition, and who is in it. */
export function GroupPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  const [id] = useUrlParameter('id');
  const [user] = useUrlParameter('user');
  const up = as(`${clusterHref(cluster, namespace, name)}?tab=groups`, user);
  useDeclarePageFacts(trail({ label: 'Kafka Explorer', to: listHref(cluster) }, { label: name, to: up }, { label: id }));
  const query = useQuery(groupQuery(cluster, namespace, name, id, user));
  const d = query.data;
  return (
    <div className="flex flex-col gap-4 p-4" data-kafka-group="" aria-busy={query.isFetching}>
      <header className="flex items-start gap-3">
        <WayBack key={id} fallback={up} />
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <h1 className={pageTitle}>{id}</h1>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted">
            {d === undefined ? null : (
              <>
                <StatePill g={d.group} />
                {d.group.membersUnread === true ? null : (
                  <Pill neutral="muted" title="The protocol its members speak">
                    {d.group.protocol}
                  </Pill>
                )}
                <ViaPill via={d.via} named />
              </>
            )}
            <span>
              {namespace}/{name}
            </span>
          </div>
        </div>
        <RefreshButton reading={query.isFetching} onRefresh={() => void query.refetch()} />
      </header>
      <Stale query={query} />
      {d !== undefined ? (
        <View d={d} topic={(t) => topicHref(cluster, namespace, name, t, user)} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="this consumer group" />
      )}
    </div>
  );
}

function View({ d, topic }: { d: GroupDetail; topic: (name: string) => string }): ReactNode {
  const [raw, setTab] = useUrlParameter('tab');
  const tab = raw === 'members' ? raw : 'lag';
  return (
    <>
      <dl className="flex gap-6 text-xs text-muted">
        <div className="flex flex-col gap-0.5">
          <dt>Lag</dt>
          <dd className="text-xl text-fg">
            <Lag g={d.group} />
          </dd>
        </div>
        <div className="flex flex-col gap-0.5">
          <dt>Kept by</dt>
          <dd className="text-sm font-medium text-fg">Broker {d.group.broker}</dd>
        </div>
      </dl>
      <Tabs
        id="kafka-group"
        label="This consumer group"
        tabs={[
          { key: 'lag' as const, label: 'Partitions', count: d.partitionCount },
          { key: 'members' as const, label: 'Members', count: d.group.membersUnread === true ? undefined : d.group.members },
        ]}
        value={tab}
        onPick={(t) => setTab(t === 'lag' ? '' : t)}
      />
      <div {...tabPanel('kafka-group', tab)} className="flex min-w-0 flex-col gap-4">
        {tab === 'members' ? <Members d={d} /> : <Lags d={d} topic={topic} />}
      </div>
    </>
  );
}

function Lags({ d, topic }: { d: GroupDetail; topic: (name: string) => string }): ReactNode {
  const largest = Math.max(0, ...d.partitions.map((p) => p.lag ?? 0));
  const clients = new Map(d.members.map((m) => [m.id, m.client]));
  return (
    <>
      <Notes
        notes={[
          ...brokerNotes(Object.entries(d.unread).map(([id, why]) => ({ id, why }))),
          d.partitionCount > d.partitions.length ? `${count(d.partitions.length)} of ${count(d.partitionCount)} partitions` : undefined,
        ]}
      />
      {d.partitions.length === 0 ? (
        <p className="text-sm text-muted" data-empty="">
          Nothing committed, nothing assigned.
        </p>
      ) : (
        <Windowed items={d.partitions}>
          {(shown) => (
            <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Partitions">
              {shown.map((p, i) => (
                <LagRow key={`${p.topic}/${String(p.partition)}`} p={p} heads={shown[i - 1]?.topic !== p.topic} to={d.group.unseen.includes(p.topic) ? undefined : topic(p.topic)} largest={largest} client={p.member === undefined ? undefined : (clients.get(p.member) ?? p.member)} />
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

function LagRow({ p, heads, to, largest, client }: { p: GroupPartition; heads: boolean; to: string | undefined; largest: number; client: string | undefined }): ReactNode {
  return (
    <li className="border-b border-line text-sm last:border-b-0" data-spot={`${p.topic}/${String(p.partition)}`}>
      {heads ? (
        <div className="border-b border-line bg-panel-2 px-3 py-1.5 text-xs font-medium">
          {to === undefined ? (
            <span className="flex items-center gap-2" data-unseen="">
              {p.topic}
              <Pill tone="warn" title="Deleted, or hidden from this console by an ACL">
                Not seen
              </Pill>
            </span>
          ) : (
            <Link to={to} className={`text-accent hover:underline ${focusRing}`}>
              {p.topic}
            </Link>
          )}
        </div>
      ) : null}
      <div
        className="grid grid-cols-[2.5rem_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1.5 px-3 py-2 md:grid-cols-[3rem_minmax(0,1fr)_16rem_14rem]" // style-allow: columns that line up from one row to the next
      >
        <span className="font-medium tabular-nums">{p.partition}</span>
        <span className="truncate text-xs text-muted" title={p.member}>
          {client ?? DASH}
        </span>
        <span className="text-right text-xs tabular-nums md:text-left" title="Offsets: the one committed, the next to be written">
          {count(p.committed)} <span className="text-muted">→</span> {count(p.end)}
        </span>
        <span className="col-span-3 flex items-center gap-2 md:col-span-1" title={p.committed === null ? 'Never committed' : p.lag === null ? 'End not read, or before what was committed' : 'Messages written and not yet committed'}>
          <Bar part={p.lag} whole={largest} tone="bg-warn" />
          <span className="w-20 text-right text-xs tabular-nums" data-lag={p.lag ?? ''}>
            {count(p.lag)}
          </span>
        </span>
      </div>
    </li>
  );
}

function Members({ d }: { d: GroupDetail }): ReactNode {
  return (
    <>
      <Notes notes={[d.group.members > d.members.length ? `${count(d.members.length)} of ${count(d.group.members)} members` : undefined]} />
      {d.members.length === 0 ? (
        <p className="text-sm text-muted" data-empty="">
          {d.group.membersUnread === true ? 'Members not read' : 'No member.'}
        </p>
      ) : (
        <Windowed items={d.members}>
          {(shown) => (
            <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Members">
              {shown.map((m) => (
                <MemberRow key={m.id} m={m} />
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

function MemberRow({ m }: { m: Member }): ReactNode {
  return (
    <li
      className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-0.5 border-b border-line px-3 py-2 text-sm last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_12rem_8rem]" // style-allow: columns that line up from one row to the next
      data-member={m.id}
    >
      <span className="truncate font-medium" title={m.client}>
        {m.client === '' ? DASH : m.client}
      </span>
      <span className="order-3 col-span-2 truncate font-mono text-xs text-muted md:order-none md:col-span-1" title={m.id}>
        {m.instance ?? m.id}
      </span>
      <span className="order-4 text-xs text-muted tabular-nums md:order-none">{m.host}</span>
      <span className="text-right text-xs tabular-nums" title={m.partitions === null ? 'Its assignment is not one a consumer has' : undefined}>
        {count(m.partitions)} {m.partitions === 1 ? 'partition' : 'partitions'}
      </span>
    </li>
  );
}
