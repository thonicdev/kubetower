import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { FilterBox, FilterTile, Pending, Pill, TileGrid, Windowed, btnSecondary, focusRingInside, useUrlParameter } from '@kubetower/ui';

import { groupHref, groupsQuery, type Group, type Groups } from './data';
import { Bar, DASH, count } from './parts';
import { Notes, Problem, Stale, brokerNotes, unreadHint } from './states';

/** The consumer groups of a Kafka cluster, or those that read one topic, the
 *  furthest behind first. They are asked for when this is drawn, not before. */
export function GroupsView({ cluster, namespace, name, topic, user }: { cluster: string; namespace: string; name: string; topic?: string; user: string }): ReactNode {
  const query = useQuery(groupsQuery(cluster, namespace, name, topic, user));
  return (
    <>
      <Stale query={query} />
      {query.data !== undefined ? (
        <List d={query.data} href={(id) => groupHref(cluster, namespace, name, id, user)} reread={() => void query.refetch()} reading={query.isFetching} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="the consumer groups" />
      )}
    </>
  );
}

const SHOWS = ['all', 'behind', 'empty', 'unread'] as const;
type Show = (typeof SHOWS)[number];

export function showsGroup(g: Group, f: Show): boolean {
  switch (f) {
    case 'behind':
      return g.lag !== null && g.lag > 0;
    case 'empty':
      return g.unread === undefined && g.membersUnread !== true && g.members === 0;
    case 'unread':
      return g.unread !== undefined;
    default:
      return true;
  }
}

function List({ d, href, reread, reading }: { d: Groups; href: (id: string) => string; reread: () => void; reading: boolean }): ReactNode {
  const [raw, setShow] = useUrlParameter('groups');
  const [filter, setFilter] = useUrlParameter('group');
  const [sort, setSort] = useUrlParameter('groupsort');
  const show: Show = (SHOWS as readonly string[]).includes(raw) ? (raw as Show) : 'all';
  const wanted = filter.trim().toLowerCase();
  const list = d.groups.filter((g) => showsGroup(g, show) && g.id.toLowerCase().includes(wanted));
  if (sort !== 'name') list.sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1));
  const largest = Math.max(0, ...list.map((g) => g.lag ?? 0));
  const tile = (f: Show, label: string, tone: 'warn' | undefined) => {
    const n = d.groups.filter((g) => showsGroup(g, f)).length;
    return (
      <FilterTile
        key={f}
        data-filter={f}
        count={`${d.complete ? '' : '≥ '}${String(n)}`}
        label={label}
        tone={n === 0 ? undefined : tone}
        pressed={show === f}
        onClick={() => setShow(f === 'all' || f === show ? '' : f)}
      />
    );
  };
  const blind = d.groups.filter((g) => g.unseen.length > 0).length;
  const notes = (
    <Notes
      notes={[
        ...brokerNotes(Object.entries(d.unread).map(([id, why]) => ({ id, why }))),
        d.offline > 0 ? `${count(d.offline)} partitions of __consumer_offsets have no leader` : undefined,
        d.unplaced ? '__consumer_offsets not seen here' : undefined,
        d.hidden ? 'An ACL may hide some groups' : undefined,
        blind > 0 ? `${count(blind)} ${blind === 1 ? 'group reads a topic' : 'groups read topics'} not seen here: deleted, or hidden by an ACL` : undefined,
        d.past > 0 ? `Limit reached: ${count(d.total - d.past)} of ${count(d.total)} groups read` : undefined,
        d.share > 0 ? `${count(d.share)} share ${d.share === 1 ? 'group' : 'groups'} not listed` : undefined,
      ]}
    />
  );
  const again = (
    <button type="button" className={`${btnSecondary} shrink-0 whitespace-nowrap`} onClick={reread} disabled={reading} data-reread="">
      Read again
    </button>
  );
  if (d.groups.length === 0) {
    return (
      <>
        <div className="flex items-center justify-between gap-2">
          <p className="text-sm" data-empty={d.complete ? 'none' : 'unknown'}>
            {d.complete ? 'No consumer group.' : 'The consumer groups could not all be read.'}
          </p>
          {again}
        </div>
        {notes}
      </>
    );
  }
  return (
    <>
      <TileGrid density="compact" label="Filter the groups">
        {tile('all', 'Groups', undefined)}
        {tile('behind', 'Behind', 'warn')}
        {tile('empty', 'No member', undefined)}
        {d.groups.some((g) => g.unread !== undefined) ? tile('unread', 'Not read', 'warn') : null}
      </TileGrid>
      {notes}
      <div className="flex items-center justify-between gap-2 max-sm:flex-wrap">
        <span className="flex shrink-0 gap-2">
          <button type="button" className={`${btnSecondary} shrink-0 whitespace-nowrap`} aria-pressed={sort === 'name'} onClick={() => setSort(sort === 'name' ? '' : 'name')} data-sort="">
            Sort: {sort === 'name' ? 'name' : 'lag'}
          </button>
          {again}
        </span>
        <FilterBox name="group" value={filter} onChange={setFilter} label="Filter the groups by name" placeholder="Group" />
      </div>
      {list.length === 0 ? (
        <p className="text-sm text-muted">No match.</p>
      ) : (
        <Windowed items={list} key={`${show}-${wanted}-${sort}`}>
          {(shown) => (
            <ul className="overflow-hidden rounded-lg border border-line bg-panel" aria-label="Consumer groups">
              {shown.map((g) => (
                <GroupRow key={g.id} g={g} to={href(g.id)} largest={largest} />
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

/** A group's state as its broker gives it; steady, moving, or with nobody in it. */
export function StatePill({ g }: { g: Group }): ReactNode {
  if (g.unread !== undefined) {
    return (
      <Pill tone="warn" title={unreadHint(g.unread)}>
        Not read
      </Pill>
    );
  }
  if (g.membersUnread === true) {
    return (
      <Pill neutral="muted" title="State and members not read">
        Streams
      </Pill>
    );
  }
  if (g.state === 'Stable') return <Pill>Stable</Pill>;
  return g.state === 'Empty' ? <Pill neutral="muted">Empty</Pill> : <Pill tone="warn">{g.state ?? DASH}</Pill>;
}

/** The lag that is known, and how many partitions have none: never a zero for
 *  what nobody said. */
export function Lag({ g }: { g: Group }): ReactNode {
  return (
    <span className="flex items-baseline justify-end gap-1.5 tabular-nums" data-lag={g.lag ?? ''}>
      <span className="font-medium">{count(g.lag)}</span>
      {g.unknown === 0 ? null : (
        <span className="text-xs text-muted" title={`${count(g.unknown)} ${g.unknown === 1 ? 'partition' : 'partitions'} not in this sum: never committed, or not read`}>
          +{count(g.unknown)} ?
        </span>
      )}
    </span>
  );
}

/** One line where the row has room for it, not where the window has: the menu
 *  beside the page comes and goes. With less, the topics go under the name, so
 *  it is the last thing to give way. */
function GroupRow({ g, to, largest }: { g: Group; to: string; largest: number }): ReactNode {
  const known = g.unread === undefined && g.membersUnread !== true;
  return (
    <li className="@container border-b border-line last:border-b-0" data-group={g.id}>
      <Link
        to={to}
        className={`grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1.5 px-3 py-2.5 text-sm hover:bg-panel-2 @2xl:grid-cols-[minmax(0,1fr)_9rem_6rem_12rem] @[60rem]:grid-cols-[minmax(0,1fr)_9rem_6rem_minmax(0,14rem)_12rem] ${focusRingInside}`} // style-allow: columns that line up from one row to the next
      >
        <span className="truncate font-medium @max-xs:col-span-2 @max-xs:wrap-anywhere @max-xs:whitespace-normal" title={g.id} data-name="">
          {g.id}
        </span>
        <span className="flex justify-self-end @max-xs:order-1 @max-xs:col-span-2 @max-xs:justify-self-start @2xl:row-span-2 @2xl:justify-self-start @[60rem]:row-span-1">
          <StatePill g={g} />
        </span>
        <span className="hidden text-xs text-muted tabular-nums @2xl:row-span-2 @2xl:block @[60rem]:row-span-1">{known ? `${count(g.members)} ${g.members === 1 ? 'member' : 'members'}` : DASH}</span>
        <span className="truncate text-xs text-muted @max-xs:col-span-2 @2xl:col-start-1 @2xl:row-start-2 @[60rem]:col-start-auto @[60rem]:row-start-auto" title={g.topics.join('\n')}>
          {g.topics.length === 0 ? DASH : g.topics[0]}
          {g.topicCount > 1 ? ` +${count(g.topicCount - 1)}` : ''}
        </span>
        <span className="flex w-44 items-center gap-2 justify-self-end @max-xs:order-2 @max-xs:col-span-2 @max-xs:w-full @2xl:row-span-2 @2xl:w-auto @2xl:justify-self-stretch @[60rem]:row-span-1" title="Messages written and not yet committed">
          <Bar part={g.lag} whole={largest} tone="bg-warn" />
          <span className="w-28 shrink-0">
            <Lag g={g} />
          </span>
        </span>
      </Link>
    </li>
  );
}
