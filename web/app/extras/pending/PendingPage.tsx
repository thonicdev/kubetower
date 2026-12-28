import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useMemo, useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import { Breakable, Failure, ListHead, Mark, PageHeader, Pending as Waiting, WayBack, btnSecondary, focusRing, useDeclarePageFacts } from '@kubetower/ui';

import {
  CATEGORIES,
  CATEGORY_HINT,
  CATEGORY_LABEL,
  PAGE_ROWS,
  ago,
  format,
  pageQuery,
  podHref,
  type Category,
  type Failure as FailureData,
  type PageAnswer,
  type Row,
} from './data';
import { Outline, Slots, levelOf } from './figures';
import { NodeBars, QuotaBar, SectionNote } from './parts';
import { mainReason } from './reasons';
import { PodView } from './PodView';

/** The filter that shows the workloads whose pods could not be created. */
const CREATE = 'create';
type Filter = Category | typeof CREATE | '';

/**
 * Pending, at `/c/:cluster/x/pending`: every pod that waits, filed by why.
 *
 * **Read top-down**: a head that counts each reason and filters the list; the
 * pods, longest waiting first, each with the nodes that refused it, its reason
 * and the node that comes closest; the nodes' room, with the picked pod's request laid over it; the
 * workloads that cannot even create their pods (a quota refuses a pod before
 * it exists, so it is never Pending). The address carries `cat` and `ns`, so a
 * link lands on the same view.
 *
 * Nothing here changes a cluster.
 */
export function PendingPage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  useDeclarePageFacts({ title: 'Pod Debugging' });
  const [params, setParams] = useSearchParams();
  const filter = (params.get('cat') ?? '') as Filter;
  const ns = params.get('namespace') ?? params.get('ns') ?? '';
  const query = useQuery({ ...pageQuery(cluster, ''), placeholderData: keepPreviousData });
  const page = query.data;
  const set = (name: string, value: string) =>
    setParams(
      (current) => {
        const out = new URLSearchParams(current);
        if (name === 'namespace') out.delete('ns');
        if (value === '') out.delete(name);
        else out.set(name, value);
        return out;
      },
      { replace: true },
    );

  return (
    <div id="pending" className="flex flex-col gap-4 p-4" aria-busy={query.isFetching}>
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0 flex-1 max-sm:basis-full">
          {page === undefined ? <h1 className="text-xl font-medium">Pod Debugging</h1> : <Head page={page} ns={ns} filter={filter} onFilter={(v) => set('cat', v)} />}
        </div>
        <span className="ml-auto flex items-center gap-2">
          {page === undefined ? null : <NamespacePicker page={page} ns={ns} onPick={(v) => set('namespace', v)} />}
          <button type="button" className={btnSecondary} onClick={() => void query.refetch()} disabled={query.isFetching}>
            {query.isFetching ? 'Reading…' : 'Read again'}
          </button>
        </span>
      </div>
      {page === undefined ? (
        query.isError ? (
          <Failure error={query.error} onRetry={() => void query.refetch()} />
        ) : (
          <Waiting what="the pods that wait" />
        )
      ) : (
        <>
          {query.isError ? <Failure error={query.error} onRetry={() => void query.refetch()} /> : null}
          <Body cluster={cluster} page={page} filter={filter} ns={ns} />
        </>
      )}
    </div>
  );
}

/** How many wait and why, each reason a filter. Pods that were not read are said so, never counted as none. */
function Head({ page, ns, filter, onFilter }: { page: PageAnswer; ns: string; filter: Filter; onFilter: (f: string) => void }): ReactNode {
  const here = (r: { namespace: string }) => ns === '' || r.namespace === ns;
  const rows = page.rows.filter(here);
  return (
    <ListHead
      title="Pod Debugging"
      noun="pending"
      one="pending"
      total={page.pods.state === 'read' ? rows.length : null}
      floor={page.capped || !page.pods.complete}
      picked={filter}
      onPick={onFilter}
      parts={[
        { key: CREATE, level: 'bad', label: 'Cannot create pods', count: page.failures.filter(here).length, floor: !page.failuresRead.complete, hint: 'Workloads whose pods were refused before they existed: quota, admission policy' },
        ...CATEGORIES.map((c) => ({ key: c, level: levelOf(c), label: CATEGORY_LABEL[c], hint: CATEGORY_HINT[c], count: rows.filter((r) => r.main === c).length })),
      ]}
    />
  );
}

function NamespacePicker({ page, ns, onPick }: { page: PageAnswer; ns: string; onPick: (ns: string) => void }): ReactNode {
  const namespaces = useMemo(() => [...new Set([...page.rows.map((r) => r.namespace), ...page.failures.map((f) => f.namespace)])].sort(), [page]);
  return (
    <select
      aria-label="Namespace"
      value={ns}
      onChange={(e) => onPick(e.target.value)}
      className={`rounded-md border border-line bg-panel px-2 py-1 text-xs ${focusRing}`}
    >
      <option value="">All namespaces</option>
      {namespaces.map((n) => (
        <option key={n} value={n}>
          {n}
        </option>
      ))}
    </select>
  );
}

function Body({ cluster, page, filter, ns }: { cluster: string; page: PageAnswer; filter: Filter; ns: string }): ReactNode {
  const [picked, setPicked] = useState('');
  const inScope = useMemo(() => (ns === '' ? page.rows : page.rows.filter((r) => r.namespace === ns)), [page.rows, ns]);
  const failures = useMemo(() => (ns === '' ? page.failures : page.failures.filter((f) => f.namespace === ns)), [page.failures, ns]);
  const rows = filter === '' || filter === CREATE ? inScope : inScope.filter((r) => r.main === filter);
  const pickedRow = inScope.find((r) => `${r.namespace}/${r.name}` === picked);
  const nothing = page.total === 0 && page.failures.length === 0 && page.pods.state === 'read';

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <SectionNote what="Pods" section={page.pods} />
        {page.capped ? <p className="text-xs text-warn">First {page.total} pending pods only</p> : null}
        <SectionNote what="Nodes" section={page.nodes} />
        <SectionNote what="Pods on the nodes" section={page.placed} />
        <SectionNote what="Workloads that cannot create pods" section={page.failuresRead} />
      </div>

      {nothing ? (
        <section data-nothing-pending="" className="flex items-center gap-3 rounded-lg border border-ok/40 bg-ok/10 px-3.5 py-3 text-sm">
          <span className="text-ok">✓</span>
          <span>{page.pods.complete ? 'Nothing pending' : 'Nothing pending in the namespaces you may read'}</span>
        </section>
      ) : (
        <>
          {filter === CREATE ? (
            <Failures failures={failures} />
          ) : (
            <div className="grid grid-cols-1 gap-4 xl:grid-cols-[3fr_2fr]">
              <PodList cluster={cluster} rows={rows} read={page.read} picked={picked} onPick={setPicked} />
              <section aria-label="Nodes" className="flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-panel px-3.5 py-3">
                <h2 className="flex items-baseline gap-2 text-sm font-semibold" title="Requested against allocatable; a picked pod's request is laid over each node, green where it fits, red where not">
                  Room on the nodes
                  {pickedRow === undefined ? null : (
                    <span data-picked="" className="truncate text-2xs font-normal text-muted">
                      + {pickedRow.name}: {format('cpu', pickedRow.request['cpu'] ?? 0)} CPU, {format('memory', pickedRow.request['memory'] ?? 0)}
                    </span>
                  )}
                </h2>
                {page.nodes.state === 'read' ? (
                  <NodeBars bars={page.bars} {...(pickedRow === undefined ? {} : { request: pickedRow.request })} />
                ) : (
                  <p className="text-xs text-warn">Nodes not readable</p>
                )}
              </section>
            </div>
          )}
          {filter !== CREATE && failures.length > 0 ? <Failures failures={failures} /> : null}
        </>
      )}
    </div>
  );
}

/**
 * The pods, PAGE_ROWS at a time: a cluster with thousands waiting draws one
 * screen of rows, never all of them.
 */
function PodList({ cluster, rows, read, picked, onPick }: { cluster: string; rows: readonly Row[]; read: string; picked: string; onPick: (key: string) => void }): ReactNode {
  const [pages, setPages] = useState(1);
  const shown = rows.slice(0, pages * PAGE_ROWS);
  return (
    <section aria-label="Pending pods" className="flex min-w-0 flex-col gap-2">
      {rows.length === 0 ? <p className="text-xs text-muted">None</p> : null}
      <ul className={rows.length === 0 ? 'hidden' : 'overflow-hidden rounded-lg border border-line bg-panel'}>
        {shown.map((r) => {
          const key = `${r.namespace}/${r.name}`;
          return <PodRow key={key} cluster={cluster} row={r} read={read} picked={key === picked} onPick={() => onPick(key === picked ? '' : key)} />;
        })}
      </ul>
      {rows.length > shown.length ? (
        <button type="button" className={`self-start text-xs text-accent underline ${focusRing}`} onClick={() => setPages((p) => p + 1)}>
          Show {Math.min(PAGE_ROWS, rows.length - shown.length)} more of {rows.length - shown.length}
        </button>
      ) : null}
    </section>
  );
}

/**
 * One pod: the nodes that refused it, its reason in words, how long it waits
 * and the node that comes closest. The drawing is a button that lays its
 * request over the nodes; a click anywhere on the row but its name does too.
 */
function PodRow({ cluster, row: r, read, picked, onPick }: { cluster: string; row: Row; read: string; picked: boolean; onPick: () => void }): ReactNode {
  const level = levelOf(r.main);
  const first = r.stage === 'unschedulable' ? mainReason(r) : undefined;
  return (
    <li
      data-row={`${r.namespace}/${r.name}`}
      data-main={r.main}
      onClick={onPick}
      className={`grid cursor-pointer grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-2.5 border-b border-line/50 px-2 py-1.5 last:border-b-0 hover:bg-panel-2 ${picked ? 'bg-panel-2' : ''}`}
    >
      <button
        type="button"
        aria-pressed={picked}
        aria-label={`Lay the request of ${r.namespace}/${r.name} over the nodes`}
        title="Lay its request over the nodes"
        onClick={(e) => {
          e.stopPropagation();
          onPick();
        }}
        className={`row-span-2 rounded-md p-1 pointer-coarse:min-h-11 ${picked ? 'ring-1 ring-accent ring-inset' : ''} ${focusRing}`}
      >
        {first !== undefined && r.verdict.total > 0 ? <Slots refused={first.nodes} total={r.verdict.total} level={level} /> : <Outline level={level} />}
      </button>
      <span className="min-w-0 text-sm leading-5 max-sm:wrap-anywhere sm:flex sm:items-baseline sm:gap-1">
        <Link data-name="" title={r.name} to={podHref(cluster, r.namespace, r.name)} onClick={(e) => e.stopPropagation()} className={`font-medium hover:underline sm:min-w-0 sm:truncate ${focusRing}`}>
          {r.name}
        </Link>{' '}
        <span data-namespace="" title={r.namespace} className="text-xs text-muted sm:max-w-1/3 sm:shrink-0 sm:truncate">
          {r.namespace}
        </span>
      </span>
      <span className="text-right text-xs leading-5 text-muted tabular-nums">{ago(r.since ?? r.created, read)}</span>
      <span className="col-start-2 min-w-0 sm:col-span-2 sm:flex sm:items-start sm:gap-2.5">
        <span className="flex min-w-0 items-start gap-1.5 text-xs leading-4 sm:flex-1" data-why={level} title={r.message}>
          <span className="flex h-4 shrink-0 items-center">
            <Mark level={level} size={11} />
          </span>
          <span className="min-w-0 max-sm:wrap-anywhere sm:truncate">
            {CATEGORY_LABEL[r.main]}
            {r.stage === 'gated' ? null : <span className="text-muted"> · <Breakable text={summary(r)} /></span>}
          </span>
        </span>
        {r.closest === undefined ? null : <Closest node={r.closest.node} failing={r.closest.failing} />}
      </span>
    </li>
  );
}

/** The end of a node's name, which tells it from its neighbours. */
const TAIL = 12;

/** The node that comes closest. Beside the reason a long name gives way in its middle; under it, on a phone, it is whole. */
function Closest({ node, failing }: { node: string; failing: number }): ReactNode {
  return (
    <span data-closest={node} title={node} className="block text-2xs leading-4 text-muted tabular-nums max-sm:wrap-anywhere sm:flex sm:max-w-48 sm:shrink-0 sm:whitespace-pre">
      {'closest '}
      <span className="text-fg sm:flex sm:min-w-0">
        <span className="sm:min-w-0 sm:truncate">{node.slice(0, -TAIL)}</span>
        <span className="sm:shrink-0">{node.slice(-TAIL)}</span>
      </span>
      {` · ${String(failing)} failed`}
    </span>
  );
}

/** The reason in one line: that of the word before it, with its count. */
function summary(r: Row): string {
  const first = mainReason(r);
  if (r.stage !== 'unschedulable' || first === undefined) return r.message;
  const more = (r.verdict.reasons?.length ?? 1) - 1;
  const nodes = first.nodes < 0 ? '' : r.verdict.total > 0 ? ` (${first.nodes}/${r.verdict.total} nodes)` : '';
  return `${first.text}${nodes}${more > 0 ? ` + ${more} more` : ''}`;
}

function Failures({ failures }: { failures: readonly FailureData[] }): ReactNode {
  return (
    <section aria-label="Workloads that cannot create pods" className="flex flex-col gap-2 rounded-lg border border-line bg-panel px-3.5 py-3">
      <h2 className="flex items-center gap-1.5 text-sm font-semibold" title="Pods refused before they existed, from the FailedCreate events of the last hour">
        <Mark level="bad" size={12} />
        Workloads that cannot create pods
      </h2>
      <ul className="flex flex-col gap-2">
        {failures.slice(0, PAGE_ROWS).map((f) => (
          <li key={`${f.namespace}/${f.kind}/${f.name}`} data-failure={f.category} className="flex flex-col gap-1 border-t border-line pt-2 text-xs">
            <div className="flex flex-wrap items-baseline gap-2">
              <span className="min-w-0 font-semibold wrap-anywhere">
                <span className="text-muted">
                  {f.namespace}/{f.kind}/
                </span>
                {f.name}
              </span>
              <span className="text-2xs">{f.category}</span>
              <span className="ml-auto text-2xs text-muted">×{f.count}</span>
            </div>
            <p className="text-muted wrap-anywhere">
              <Breakable text={f.message} />
            </p>
            {f.quota?.hard === undefined || f.quota.used === undefined ? null : <QuotaBar quota={f.quota} />}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** One pod's own page, at `/c/:cluster/x/pending/:namespace/:name`. */
export function PodPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  useDeclarePageFacts({ title: `Pod Debugging · ${name}` });
  return (
    <div className="flex flex-col gap-4 p-4">
      <PageHeader
        heading="h1"
        back={<WayBack fallback={`/c/${encodeURIComponent(cluster)}/x/pending`} />}
        kind="Pod"
        name={name}
        namespace={namespace}
        cluster={cluster}
        actions={
          <Link to={`/c/${encodeURIComponent(cluster)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`} className={`text-xs text-accent hover:underline max-sm:w-full max-sm:pl-10 ${focusRing}`}>
            Open the pod
          </Link>
        }
        // On a phone the whole name, on two lines where it needs them, and the link under it.
        className="max-sm:flex-wrap max-sm:[&_:is(h1,[data-header-context])]:overflow-visible max-sm:[&_:is(h1,[data-header-context])]:whitespace-normal max-sm:[&_:is(h1,[data-header-context])]:wrap-anywhere"
      />
      <PodView cluster={cluster} namespace={namespace} name={name} />
    </div>
  );
}

