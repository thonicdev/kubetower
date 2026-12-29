import { useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Breakable, FilterBox, FilterTile, Pending, Pill, TileGrid, Windowed, btnSecondary, RefreshButton, useUrlParameter } from '@kubetower/ui';

import { aclsQuery, type Principal, type Rule, type Rules } from './data';
import { count } from './parts';
import { Notes, Problem, Stale, noteOf } from './states';

/** Who may do what in a Kafka cluster, as its brokers have it. Asked for when
 *  this is drawn, not before. */
export function AclsView({ cluster, namespace, name, user }: { cluster: string; namespace: string; name: string; user: string }): ReactNode {
  const query = useQuery(aclsQuery(cluster, namespace, name, user));
  return (
    <>
      <Stale query={query} />
      {query.data !== undefined ? (
        <List d={query.data} reread={() => void query.refetch()} reading={query.isFetching} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="the ACLs" />
      )}
    </>
  );
}

type Show = 'all' | 'denied' | 'undeclared';

export function showsRule(r: Rule, f: Show): boolean {
  return f === 'denied' ? !r.allow : f === 'undeclared' ? !r.declared : true;
}

/** The principals that keep a rule once filtered, with those rules alone; one
 *  found by its own name keeps them all. */
export function kept(list: readonly Principal[], f: Show, text: string): Principal[] {
  const wanted = text.trim().toLowerCase();
  return list.flatMap((p) => {
    const named = p.name.toLowerCase().includes(wanted);
    const rules = p.rules.filter((r) => showsRule(r, f) && (named || r.name.toLowerCase().includes(wanted)));
    return rules.length === 0 ? [] : [{ ...p, rules }];
  });
}

function List({ d, reread, reading }: { d: Rules; reread: () => void; reading: boolean }): ReactNode {
  const [raw, setShow] = useUrlParameter('rules');
  const [filter, setFilter] = useUrlParameter('acl');
  // Worth a mark only where the KafkaUsers were all read and some rule is one's.
  const marked = d.users.state === 'read' && d.users.complete && d.principals.some((p) => p.rules.some((r) => r.declared));
  const show: Show = raw === 'denied' || (raw === 'undeclared' && marked) ? raw : 'all';
  const again = (
    <RefreshButton reading={reading} onRefresh={reread} title="Read the ACLs again" />
  );
  const notes = (
    <Notes
      notes={[
        d.past > 0 ? `Limit reached: ${count(d.total - d.past)} of ${count(d.total)} rules listed` : undefined,
        d.supersCut === true ? `Only ${count(d.superUsers.length)} super users listed` : undefined,
        d.configured ? noteOf('KafkaUsers', d.users) : undefined,
      ]}
    />
  );
  const supers =
    d.superUsers.length === 0 ? null : (
      <dl className="flex flex-wrap items-center gap-1.5 text-xs" data-supers="">
        <dt className="text-muted">Super users</dt>
        {d.superUsers.map((s) => (
          <dd key={s} className="max-w-full">
            <Pill title="No rule stops them">
              <span className="wrap-anywhere">{s}</span>
            </Pill>
          </dd>
        ))}
      </dl>
    );
  if (!d.configured || d.principals.length === 0) {
    return (
      <>
        <div className="flex items-center justify-between gap-2">
          <p className="text-sm" data-empty={d.configured ? 'no-rule' : 'no-authorization'}>
            {d.configured ? 'No rule.' : 'No authorization is configured.'}
          </p>
          {again}
        </div>
        {d.configured ? supers : null}
        {notes}
      </>
    );
  }
  const floor = d.past > 0 ? '≥ ' : '';
  const tile = (f: Show, label: string, tone: 'warn' | undefined, n: number) => (
    <FilterTile key={f} data-filter={f} count={`${floor}${String(n)}`} label={label} tone={n === 0 ? undefined : tone} pressed={show === f} onClick={() => setShow(f === 'all' || f === show ? '' : f)} />
  );
  const rules = (f: Show) => d.principals.reduce((n, p) => n + p.rules.filter((r) => showsRule(r, f)).length, 0);
  const list = kept(d.principals, show, filter);
  return (
    <>
      <TileGrid density="compact" label="Filter the rules">
        {tile('all', 'Rules', undefined, rules('all'))}
        {tile('denied', 'Denied', undefined, rules('denied'))}
        {marked ? tile('undeclared', 'Not declared', 'warn', rules('undeclared')) : null}
      </TileGrid>
      {supers}
      {notes}
      <div className="flex flex-wrap items-center justify-between gap-2 pointer-coarse:gap-y-3.5">
        {/* On a phone the box is under the button: 14px, so that no press meant for one reaches the other. */}
        {again}
        <FilterBox name="acl" value={filter} onChange={setFilter} label="Filter the rules by principal or resource" placeholder="Principal or resource" />
      </div>
      {list.length === 0 ? (
        <p className="text-sm text-muted">No match.</p>
      ) : (
        <Windowed items={list} key={`${show}-${filter}`}>
          {(shown) => (
            <ul className="flex flex-col gap-3" aria-label="ACLs">
              {shown.map((p) => (
                <PrincipalCard key={p.name} p={p} marked={marked} />
              ))}
            </ul>
          )}
        </Windowed>
      )}
    </>
  );
}

/** How many rules of one principal are drawn before the rest is asked for. */
const SHOWN = 50;

function PrincipalCard({ p, marked }: { p: Principal; marked: boolean }): ReactNode {
  const [all, setAll] = useState(false);
  const shown = all ? p.rules : p.rules.slice(0, SHOWN);
  return (
    <li className="overflow-hidden rounded-lg border border-line bg-panel" data-principal={p.name}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-line px-3 py-2 text-sm">
        <h2 className="min-w-0 font-medium wrap-anywhere">{p.name}</h2>
        {p.super === true ? <Pill title="No rule stops them">Super user</Pill> : null}
        {p.user === undefined ? null : <Pill neutral="muted">KafkaUser {p.user}</Pill>}
      </div>
      <ul>
        {shown.map((r) => (
          <RuleRow key={`${r.resource}/${r.name}/${r.pattern}/${r.host}/${String(r.allow)}/${String(r.declared)}`} r={r} marked={marked} />
        ))}
      </ul>
      {shown.length === p.rules.length ? null : (
        <div className="border-t border-line px-3 py-2">
          <button type="button" className={btnSecondary} onClick={() => setAll(true)} data-more="">
            {count(p.rules.length - shown.length)} more
          </button>
        </div>
      )}
    </li>
  );
}

function RuleRow({ r, marked }: { r: Rule; marked: boolean }): ReactNode {
  return (
    <li
      className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-4 gap-y-1 border-b border-line px-3 py-2 text-sm last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]" // style-allow: columns that line up from one row to the next
      data-rule={r.name}
    >
      <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
        <span className="text-xs text-muted">{r.resource}</span>
        {r.resource === 'cluster' ? null : <span className="min-w-0 wrap-anywhere"><Breakable text={r.name} /></span>}
        {r.pattern === 'literal' ? null : <span className="text-xs text-muted">{r.pattern}</span>}
        {r.host === '*' ? null : <span className="text-xs wrap-anywhere text-muted">from <Breakable text={r.host} /></span>}
      </span>
      <span className="col-span-2 row-start-2 text-xs text-muted md:col-span-1 md:row-start-auto md:text-sm">{r.operations.join(', ')}</span>
      <span className="col-start-2 row-start-1 flex flex-wrap justify-end gap-1 max-sm:flex-col max-sm:items-end md:col-start-3">
        {marked && !r.declared ? (
          <Pill tone="warn" title="No KafkaUser declares it">
            Not declared
          </Pill>
        ) : null}
        {r.allow ? <Pill>Allowed</Pill> : <Pill tone="bad">Denied</Pill>}
      </span>
    </li>
  );
}
