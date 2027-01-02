import { useRef, useState, type ReactNode } from 'react';
import { Link, useParams } from 'react-router';
import { Breakable, HEAD_ROW, Pill, ROW, TABLE, bodyCell, btnSecondary, focusRing, headCell, FilterBox, PhoneList, PhoneRow, usePhone } from '@kubetower/ui';

import type { Ask, Flows, Overview, PolicyRow } from './data';
import { IsolationChips } from './parts';

/** The tables under the graph: `pods` (one page from the server), `policies`,
 *  `idle` (policies selecting nothing), `namespaces` and `deny` (default-deny
 *  namespaces). */
export type ListKey = 'pods' | 'policies' | 'idle' | 'namespaces' | 'deny' | 'flows';

/** A policy's kind, short. */
const KIND: Readonly<Record<string, string>> = { NetworkPolicy: 'NP', CiliumNetworkPolicy: 'CNP', CiliumClusterwideNetworkPolicy: 'CCNP',
  'Calico NetworkPolicy': 'Calico NP',
  'Calico GlobalNetworkPolicy': 'Calico GNP',
  AdminNetworkPolicy: 'ANP',
  BaselineAdminNetworkPolicy: 'BANP',
};

/** Rows a client-side table draws at most; the server caps its own lists too. */
export const ROWS = 200;

/** Pod rows drawn at most: the server's page. */
export const POD_ROWS = 300;

type Go = (next: Record<string, string>) => void;

export function Lists({ overview, flows, ask, list, go }: { overview: Overview; flows?: Flows | undefined; ask: Ask; list: ListKey; go: Go }): ReactNode {
  // Sent on Enter: the server answers it.
  const [typed, setTyped] = useState(ask.q);
  // The address changes it too: a workload of the drawing, or Back.
  const [asked, setAsked] = useState(ask.q);
  if (asked !== ask.q) {
    setAsked(ask.q);
    setTyped(ask.q);
  }
  const tab = (key: ListKey, label: string, count: number) => {
    const on = list === key || (key === 'policies' && list === 'idle') || (key === 'namespaces' && list === 'deny');
    return (
      <button
        type="button"
        data-list-tab={key}
        aria-pressed={on}
        onClick={() => go({ list: key === 'pods' ? '' : key })}
        className={`rounded-md px-2.5 py-1 text-sm ${on ? 'bg-panel text-fg' : 'text-muted hover:text-fg'} ${focusRing}`}
      >
        {label} <span className="text-muted tabular-nums">{count}</span>
      </button>
    );
  };
  return (
    <section aria-label="Lists" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1 pointer-coarse:gap-y-2">
        {tab('pods', 'Pods', overview.pods.total)}
        {tab('policies', 'Policies', overview.policiesTotal)}
        {tab('namespaces', 'Namespaces', overview.namespacesTotal)}
        {flows !== undefined && flows.state === 'read' ? tab('flows', 'Flows', flows.rows.length) : null}
        {list === 'pods' ? (
          <FilterBox name="q" value={typed} label="Find" placeholder="namespace/pod or workload" onChange={setTyped} onEnter={() => go({ q: typed, offset: '' })} className="sm:ml-auto" />
        ) : null}
      </div>
      {list === 'flows' && flows !== undefined ? (
        <FlowTable flows={flows} />
      ) : list === 'policies' || list === 'idle' ? (
        <Policies rows={list === 'idle' ? overview.policies.filter((p) => p.selects === 0) : overview.policies} total={overview.policiesTotal} idle={list === 'idle'} go={go} />
      ) : list === 'namespaces' || list === 'deny' ? (
        <Namespaces overview={overview} onlyDeny={list === 'deny'} go={go} />
      ) : (
        <Pods overview={overview} ask={ask} go={go} />
      )}
    </section>
  );
}

// The console's table look (`tableLook.ts`), named in each cell so its test
// reads it: one body size, heading and row height with every list. A cell
// whose content is several lines is `wrap`.

function Pods({ overview, ask, go }: { overview: Overview; ask: Ask; go: Go }): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const page = overview.pods;
  // The server pages at 300; the cap holds here too, whatever it sent.
  const rows = page.rows.slice(0, POD_ROWS);
  const end = page.offset + rows.length;
  return (
    <div className="flex flex-col gap-2">
      {ask.show !== '' ? (
        <p className="flex items-center gap-2 text-xs">
          <Pill>{ask.show === 'in' ? 'isolated in' : ask.show === 'out' ? 'isolated out' : ask.show === 'open' ? 'not isolated' : 'host network'}</Pill>
          <button type="button" className={`text-accent underline ${focusRing}`} onClick={() => go({ show: '', offset: '' })}>
            all pods
          </button>
        </p>
      ) : null}
      {rows.length === 0 ? (
        <p data-no-pods="" className="text-sm text-muted">
          No pod
        </p>
      ) : (
        <div ref={listRef} className="min-w-0">
          {phone ? (
            // The room between the filter above and the first name, which each take a finger over 44px.
            <div className="pointer-coarse:pt-1">
              <PodList rows={rows} cluster={cluster} go={go} />
            </div>
          ) : (
            <div className="min-w-0 overflow-x-auto">
              <table className={`${TABLE} w-full`} data-pods="">
                <thead>
                  <tr className={HEAD_ROW}>
                    <th className={headCell()}>Pod</th>
                    <th className={headCell()}>Workload</th>
                    <th className={headCell()}>Isolation</th>
                    <th className={headCell()}>Policies</th>
                    <th className={headCell()}>Ask</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row) => {
                    const id = `${row.namespace}/${row.name}`;
                    return (
                      <tr key={id} data-row-key={id} data-pod={id} className={ROW}>
                        <td className={bodyCell()}>
                          <Link to={`/c/${encodeURIComponent(cluster)}/pods/${encodeURIComponent(row.namespace)}/${encodeURIComponent(row.name)}`} className={`text-accent hover:underline ${focusRing}`}>
                            <span className="text-muted">{row.namespace}/</span>
                            {row.name}
                          </Link>
                        </td>
                        <td className={`${bodyCell()} text-muted`}>{row.workload}</td>
                        <td className={bodyCell()}>
                          <IsolationChips isolatedIn={row.in} isolatedOut={row.out} hostNetwork={row.hostNetwork} />
                        </td>
                        <td className={`${bodyCell()} tabular-nums`}>{row.policies}</td>
                        <td className={bodyCell()}>
                          <span className="inline-flex gap-1">
                            <button type="button" className={`text-accent underline ${focusRing}`} onClick={() => go({ from: id })} title="Ask the verdict from this pod">
                              from
                            </button>
                            <button type="button" className={`text-accent underline ${focusRing}`} onClick={() => go({ to: id })} title="Ask the verdict to this pod">
                              to
                            </button>
                          </span>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
      {page.total > rows.length ? (
        <div className="flex items-center gap-2 text-xs text-muted" data-paging="">
          <span>
            {page.offset + 1}–{end} of {page.total}
          </span>
          <button type="button" className={btnSecondary} disabled={page.offset === 0} onClick={() => go({ offset: String(Math.max(0, page.offset - POD_ROWS)) })}>
            Previous
          </button>
          <button type="button" className={btnSecondary} disabled={end >= page.total} onClick={() => go({ offset: String(end) })}>
            Next
          </button>
        </div>
      ) : null}
    </div>
  );
}

/** The pods on a phone, each with its workload. */
function PodList({ rows, cluster, go }: { rows: Overview['pods']['rows']; cluster: string; go: Go }): ReactNode {
  const ask = `relative text-accent underline pointer-coarse:after:absolute pointer-coarse:after:-inset-y-3.5 ${focusRing}`;
  return (
    <PhoneList label="Pods">
      {rows.map((row) => {
        const id = `${row.namespace}/${row.name}`;
        return (
          <PhoneRow
            key={id}
            rowKey={id}
            data-pod={id}
            name={
              <Link to={`/c/${encodeURIComponent(cluster)}/pods/${encodeURIComponent(row.namespace)}/${encodeURIComponent(row.name)}`} className={`text-accent hover:underline ${focusRing}`}>
                <span className="text-muted">{row.namespace}/</span>
                {row.name}
              </Link>
            }
          >
            <span className="flex justify-between gap-3 text-muted">
              <span data-workload="" className="min-w-0 wrap-anywhere">
                {row.workload}
              </span>
              <span className="shrink-0 tabular-nums">
                {row.policies} {row.policies === 1 ? 'policy' : 'policies'}
              </span>
            </span>
            {/* The room between "from" and the next row's name, which each take a finger over 44px. */}
            <span className="flex flex-wrap items-center gap-x-3 gap-y-1 pointer-coarse:pb-2.5">
              <IsolationChips isolatedIn={row.in} isolatedOut={row.out} hostNetwork={row.hostNetwork} />
              <span className="ml-auto inline-flex gap-7 pr-1.5">
                <button type="button" className={`${ask} pointer-coarse:after:-inset-x-2`} onClick={() => go({ from: id })} title="Ask the verdict from this pod">
                  from
                </button>
                <button type="button" className={`${ask} pointer-coarse:after:-inset-x-4.5`} onClick={() => go({ to: id })} title="Ask the verdict to this pod">
                  to
                </button>
              </span>
            </span>
          </PhoneRow>
        );
      })}
    </PhoneList>
  );
}

/** The policies on a phone: the rules under the name, on the full width, so none is broken letter by letter. */
function PolicyList({ rows }: { rows: readonly PolicyRow[] }): ReactNode {
  // A selector's or a rule's commas are where a line may end.
  const spaced = (words: string): string => words.replace(/,\s*/g, ', ');
  return (
    <PhoneList label="Policies">
      {rows.map((p) => (
        <PhoneRow
          key={`${p.kind}/${p.namespace}/${p.name}`}
          rowKey={`${p.kind}/${p.namespace}/${p.name}`}
          data-policy={`${p.namespace}/${p.name}`}
          name={
            <>
              {p.namespace === '' ? null : (
                <span className="text-muted">
                  {p.namespace}/<wbr />
                </span>
              )}
              {p.name}
            </>
          }
          end={<span className={`tabular-nums ${p.selects === 0 ? 'text-warn' : 'text-muted'}`}>{p.selects === 0 ? 'nothing' : `${String(p.selects)} ${p.selects === 1 ? 'pod' : 'pods'}`}</span>}
        >
          <span className="flex flex-wrap items-center gap-1.5 text-muted">
            <span title={p.kind}>{KIND[p.kind] ?? p.kind}</span>
            {p.types.map((t) => (
              <Pill key={t}>{t}</Pill>
            ))}
            <span className="min-w-0 wrap-anywhere">{p.selector === '' ? 'all pods' : spaced(p.selector)}</span>
          </span>
          <div className="wrap-anywhere">
            <RuleLines words={p.ingress.map(spaced)} empty={p.types.includes('Ingress') ? 'deny all ingress' : ''} />
            <RuleLines words={p.egress.map(spaced)} empty={p.types.includes('Egress') ? 'deny all egress' : ''} />
            {p.broken.length > 0 ? (
              <p className="text-bad" title={p.broken.join('; ')}>
                unreadable part
              </p>
            ) : null}
          </div>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

/** The namespaces on a phone. */
function NamespaceList({ rows, go }: { rows: Overview['namespaces']; go: Go }): ReactNode {
  return (
    <PhoneList label="Namespaces">
      {rows.map((n) => (
        <PhoneRow
          key={n.name}
          rowKey={n.name}
          data-namespace={n.name}
          name={
            // The room of a finger, unseen: 44px each way at least.
            <button type="button" className={`relative text-left text-accent hover:underline pointer-coarse:after:absolute pointer-coarse:after:top-1/2 pointer-coarse:after:left-1/2 pointer-coarse:after:h-full pointer-coarse:after:min-h-11 pointer-coarse:after:w-full pointer-coarse:after:min-w-11 pointer-coarse:after:-translate-1/2 ${focusRing}`} onClick={() => go({ ns: n.name, list: '', show: '', offset: '', node: '' })}>
              {n.name}
            </button>
          }
          end={
            <span className="text-muted tabular-nums">
              {n.policies} {n.policies === 1 ? 'policy' : 'policies'}
            </span>
          }
        >
          <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span className="inline-flex max-w-full flex-wrap items-center gap-x-1.5 whitespace-nowrap" data-isolated="in">
              <span className="w-5 shrink-0 text-muted">in</span> <Fraction part={n.isolatedIn} whole={n.pods} />
            </span>
            <span className="inline-flex max-w-full flex-wrap items-center gap-x-1.5 whitespace-nowrap" data-isolated="out">
              <span className="w-5 shrink-0 text-muted">out</span> <Fraction part={n.isolatedOut} whole={n.pods} />
            </span>
          </span>
          {n.defaultDenyIn || n.defaultDenyOut ? (
            <span className="flex flex-wrap items-center gap-1.5">
              <span className="text-muted">default deny</span>
              {n.defaultDenyIn ? <Pill tone="ok">ingress</Pill> : null}
              {n.defaultDenyOut ? <Pill tone="ok">egress</Pill> : null}
            </span>
          ) : null}
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

/** The flows on a phone. */
function FlowList({ rows }: { rows: Flows['rows'] }): ReactNode {
  return (
    <PhoneList label="Flows">
      {rows.map((f) => (
        <PhoneRow
          key={`${f.from}>${f.to}:${String(f.port)}/${f.protocol}:${f.verdict}:${f.reason ?? ''}`}
          rowKey={`${f.from}>${f.to}:${String(f.port)}/${f.protocol}:${f.verdict}:${f.reason ?? ''}`}
          data-flow-row={f.verdict}
          name={
            <>
              <Breakable text={f.from} />
              <span className="block">
                <span className="text-muted">→ </span>
                <Breakable text={f.to} />
              </span>
            </>
          }
        >
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted">
            <span className="min-w-0">
              <span className="whitespace-nowrap">{f.port === 0 ? f.protocol : `${String(f.port)}/${f.protocol}`}</span>
              {f.deniedBy.length === 0 ? null : (
                <>
                  {' · by '}
                  <Breakable text={f.deniedBy.join(', ')} />
                </>
              )}
            </span>
            <span className="ml-auto flex flex-wrap items-center justify-end gap-x-2 gap-y-1">
              <span className="tabular-nums" title={f.last}>
                {f.count} {f.count === 1 ? 'flow' : 'flows'}
              </span>
              <span className="flex" title={f.reason}>
                <Pill tone={f.verdict === 'DROPPED' ? 'bad' : f.verdict === 'FORWARDED' ? 'ok' : undefined}>{f.verdict.toLowerCase()}</Pill>
              </span>
            </span>
          </span>
        </PhoneRow>
      ))}
    </PhoneList>
  );
}

function Policies({ rows, total, idle, go }: { rows: readonly PolicyRow[]; total: number; idle: boolean; go: Go }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const shown = rows.slice(0, ROWS);
  return (
    <div className="flex flex-col gap-2">
      {idle ? (
        <button type="button" className={`self-start text-xs text-accent underline ${focusRing}`} onClick={() => go({ list: 'policies' })}>
          all policies
        </button>
      ) : null}
      {shown.length === 0 ? (
        <p className="text-sm text-muted">No policy</p>
      ) : (
        <div ref={listRef} className="min-w-0">
          {phone ? (
            <PolicyList rows={shown} />
          ) : (
            <div className="min-w-0 overflow-x-auto">
              <table className={`${TABLE} w-full`} data-policies="">
                <thead>
                  <tr className={HEAD_ROW}>
                    <th className={headCell()}>Policy</th>
                    <th className={headCell()}>Selects</th>
                    <th className={headCell()}>Types</th>
                    <th className={headCell()}>Rules</th>
                  </tr>
                </thead>
                <tbody>
                  {shown.map((p) => (
                    <tr key={`${p.kind}/${p.namespace}/${p.name}`} data-row-key={`${p.kind}/${p.namespace}/${p.name}`} data-policy={`${p.namespace}/${p.name}`} className={ROW}>
                      <td className={`${bodyCell()} wrap`}>
                        <span className="mr-1 text-2xs text-muted" title={p.kind}>
                          {KIND[p.kind] ?? p.kind}
                        </span>
                        <span className="text-muted">{p.namespace === '' ? '' : `${p.namespace}/`}</span>
                        {p.name}
                        <div className="text-2xs text-muted">{p.selector === '' ? 'all pods' : p.selector}</div>
                      </td>
                      <td className={`${bodyCell()} tabular-nums ${p.selects === 0 ? 'text-warn' : ''}`}>{p.selects === 0 ? 'nothing' : `${String(p.selects)} pods`}</td>
                      <td className={bodyCell()}>
                        <span className="inline-flex gap-1">
                          {p.types.map((t) => (
                            <Pill key={t}>{t}</Pill>
                          ))}
                        </span>
                      </td>
                      <td className={`${bodyCell()} wrap`}>
                        <RuleLines words={p.ingress} empty={p.types.includes('Ingress') ? 'deny all ingress' : ''} />
                        <RuleLines words={p.egress} empty={p.types.includes('Egress') ? 'deny all egress' : ''} />
                        {p.broken.length > 0 ? <p className="text-bad" title={p.broken.join('; ')}>unreadable part</p> : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
      {rows.length > shown.length || total > rows.length ? (
        <p className="text-xs text-muted">
          {shown.length} / {idle ? rows.length : total}
        </p>
      ) : null}
    </div>
  );
}

function RuleLines({ words, empty }: { words: readonly string[]; empty: string }): ReactNode {
  if (words.length === 0) return empty === '' ? null : <p className="text-muted">{empty}</p>;
  return (
    <ul className="flex flex-col gap-0.5">
      {words.map((w, i) => (
        <li key={i}>{w}</li>
      ))}
    </ul>
  );
}

function Namespaces({ overview, onlyDeny, go }: { overview: Overview; onlyDeny: boolean; go: Go }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const rows = onlyDeny ? overview.namespaces.filter((n) => n.defaultDenyIn || n.defaultDenyOut) : overview.namespaces;
  const shown = rows.slice(0, ROWS);
  return (
    <div className="flex flex-col gap-2">
      {onlyDeny ? (
        <button type="button" className={`self-start text-xs text-accent underline ${focusRing}`} onClick={() => go({ list: 'namespaces' })}>
          all namespaces
        </button>
      ) : null}
      {shown.length === 0 ? (
        <p className="text-sm text-muted">No namespace</p>
      ) : (
        <div ref={listRef} className="min-w-0">
          {phone ? (
            <NamespaceList rows={shown} go={go} />
          ) : (
            <div className="min-w-0 overflow-x-auto">
              <table className={`${TABLE} w-full`} data-namespaces="">
                <thead>
                  <tr className={HEAD_ROW}>
                    <th className={headCell()}>Namespace</th>
                    <th className={headCell()}>Pods</th>
                    <th className={headCell()}>Isolated in</th>
                    <th className={headCell()}>Isolated out</th>
                    <th className={headCell()}>Policies</th>
                    <th className={headCell()}>Default deny</th>
                  </tr>
                </thead>
                <tbody>
                  {shown.map((n) => (
                    <tr key={n.name} data-row-key={n.name} data-namespace={n.name} className={ROW}>
                      <td className={bodyCell()}>
                        <button type="button" className={`text-accent hover:underline ${focusRing}`} onClick={() => go({ ns: n.name, list: '', show: '', offset: '', node: '' })}>
                          {n.name}
                        </button>
                      </td>
                      <td className={`${bodyCell()} tabular-nums`}>{n.pods}</td>
                      <td className={bodyCell()}>
                        <Fraction part={n.isolatedIn} whole={n.pods} />
                      </td>
                      <td className={bodyCell()}>
                        <Fraction part={n.isolatedOut} whole={n.pods} />
                      </td>
                      <td className={`${bodyCell()} tabular-nums`}>{n.policies}</td>
                      <td className={bodyCell()}>
                        <span className="inline-flex gap-1">
                          {n.defaultDenyIn ? <Pill tone="ok">ingress</Pill> : null}
                          {n.defaultDenyOut ? <Pill tone="ok">egress</Pill> : null}
                          {!n.defaultDenyIn && !n.defaultDenyOut ? <span className="text-muted">—</span> : null}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
      {rows.length > shown.length ? (
        <p className="text-xs text-muted">
          {shown.length} / {rows.length}
        </p>
      ) : null}
    </div>
  );
}

/** "12 / 40" with a bar: a namespace's isolated share. */
function Fraction({ part, whole }: { part: number; whole: number }): ReactNode {
  const pct = whole === 0 ? 0 : Math.round((part / whole) * 100);
  return (
    <span className="inline-flex items-center gap-1.5 max-sm:max-w-full max-sm:flex-wrap" title={`${String(pct)}%`}>
      <svg viewBox="0 0 100 4" preserveAspectRatio="none" className="h-1 w-12" aria-hidden="true">
        <rect width="100" height="4" rx="2" fill="var(--color-line)" />
        <rect width={pct} height="4" rx="2" fill="var(--color-ok)" />
      </svg>
      <span className="tabular-nums">
        {part} / {whole}
      </span>
    </span>
  );
}

/** What the network plugin saw, one row per (from, to, port, verdict): solid facts, the
 *  verdict as a pill and the dropping policy when it names one. */
function FlowTable({ flows }: { flows: Flows }): ReactNode {
  const listRef = useRef<HTMLDivElement>(null);
  const phone = usePhone(listRef);
  const shown = flows.rows.slice(0, ROWS);
  return (
    <div className="flex flex-col gap-2">
      <div ref={listRef} className="min-w-0">
        {phone ? (
          <FlowList rows={shown} />
        ) : (
          <div className="min-w-0 overflow-x-auto">
            <table className={`${TABLE} w-full`} data-flow-table="">
              <thead>
                <tr className={HEAD_ROW}>
                  <th className={headCell()}>From</th>
                  <th className={headCell()}>To</th>
                  <th className={headCell()}>Port</th>
                  <th className={headCell()}>Verdict</th>
                  <th className={headCell()}>Dropped by</th>
                  <th className={headCell()}>Flows</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((f) => (
                  <tr key={`${f.from}>${f.to}:${String(f.port)}/${f.protocol}:${f.verdict}:${f.reason ?? ''}`} data-row-key={`${f.from}>${f.to}:${String(f.port)}/${f.protocol}:${f.verdict}:${f.reason ?? ''}`} data-flow-row={f.verdict} className={ROW}>
                    <td className={bodyCell()}>{f.from}</td>
                    <td className={bodyCell()}>{f.to}</td>
                    <td className={`${bodyCell()} tabular-nums`}>
                      {f.port === 0 ? f.protocol : `${String(f.port)}/${f.protocol}`}
                    </td>
                    <td className={bodyCell()}>
                      <span title={f.reason}>
                        <Pill tone={f.verdict === 'DROPPED' ? 'bad' : f.verdict === 'FORWARDED' ? 'ok' : undefined}>{f.verdict.toLowerCase()}</Pill>
                      </span>
                    </td>
                    <td className={`${bodyCell()} text-muted`}>{f.deniedBy.join(', ')}</td>
                    <td className={`${bodyCell()} tabular-nums`} title={f.last}>
                      {f.count}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {flows.rows.length > shown.length || flows.truncated ? (
        <p className="text-xs text-muted">
          {shown.length} / {flows.rows.length}
          {flows.truncated ? '+' : ''}
        </p>
      ) : null}
    </div>
  );
}
