import { useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { Link, useParams, useSearchParams } from 'react-router';
import {
  HEAD_ROW,
  ListHead,
  OldAnswer,
  Pending,
  Pill,
  ROW,
  TABLE,
  bodyCell,
  btnSecondary,
  focusRing,
  headCell,
  useDeclarePageFacts,
  type ListPart,
} from '@kubetower/ui';

import {
  age,
  bytes,
  fillKnown,
  objectHref,
  overviewQuery,
  passes,
  showOf,
  type Claim,
  type Class,
  type Overview,
  type Show,
  type Volume,
} from './data';
import { Disk, FillVia, ProblemNotice, SectionBadge, SnapshotBadge, SourceLine, Troubles, Used, diskLevel, stateOf, troublesOf } from './parts';

/** Rows drawn at once; "Show more" adds as many again. */
export const PAGE_ROWS = 100;

/**
 * The Storage Inspector page, at `/c/:cluster/x/storage`: what storage there
 * is, what is orphaned, what is filling up, and what a snapshot backs.
 *
 * A head whose counts filter (`?show=`), the kinds to switch between, then the
 * list picked. Read-only: an orphan links to its own page, where the
 * console's verbs are. One read per scope, no interval.
 */
export function Storage(): ReactNode {
  const { cluster = '' } = useParams<{ cluster: string }>();
  const [params, setParams] = useSearchParams();
  const scope = (params.get('ns') ?? '').trim();
  const show = showOf(params.get('show'));
  useDeclarePageFacts({ title: 'Storage Inspector' });
  const overview = useQuery(overviewQuery(cluster, scope));

  const pick = (next: Show) =>
    setParams(
      (p) => {
        const out = new URLSearchParams(p);
        if (next === 'all') out.delete('show');
        else out.set('show', next);
        return out;
      },
      { replace: true },
    );

  const data = overview.data;
  return (
    <div className="flex flex-col gap-4 p-4" data-storage-page="">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          {data === undefined ? (
            <h1 className="text-xl font-medium">Storage Inspector</h1>
          ) : (
            <ListHead
              title="Storage Inspector"
              noun="claims"
              one="claim"
              total={data.counts.claims}
              floor={!data.complete}
              parts={parts(data)}
              picked={show === 'all' || show === 'volumes' || show === 'classes' ? '' : show}
              onPick={(key) => pick(showOf(key))}
            />
          )}
        </div>
        <button type="button" onClick={() => void overview.refetch()} disabled={overview.isFetching} className={btnSecondary}>
          {overview.isFetching ? 'Reading…' : 'Refresh'}
        </button>
      </div>
      {scope === '' ? null : (
        <p className="flex flex-wrap items-center gap-2 text-xs text-muted">
          <Pill neutral="muted">{scope}</Pill>
          <Link to={`/c/${encodeURIComponent(cluster)}/x/storage`} className={`text-accent underline ${focusRing}`}>
            All namespaces
          </Link>
        </p>
      )}

      <OldAnswer query={overview} />
      {data === undefined ? (
        overview.isError ? (
          <ProblemNotice error={overview.error} onRetry={() => void overview.refetch()} />
        ) : (
          <Pending what="the cluster's storage" />
        )
      ) : (
        <Answer cluster={cluster} data={data} show={show} pick={pick} />
      )}
    </div>
  );
}

/** What is not calm, each a filter. What was not read is said as such, never counted as none. */
function parts(data: Overview): ListPart[] {
  const c = data.counts;
  return [
    { key: 'lost', level: 'bad', label: 'Lost', count: c.lost },
    { key: 'pending', level: 'warn', label: 'Pending', count: c.pending },
    // No claim measured: how many are full is unknown, never 0, and "Unread" says so. Some unread: those may be full too.
    fillKnown(data)
      ? { key: 'full', level: c.bad > 0 ? 'bad' : 'warn', label: c.unread > 0 ? '≥ 80 %, some not read' : '≥ 80 %', count: c.warn + c.bad }
      : { key: 'full', level: 'unknown', label: 'Fill not read', count: 0, all: true },
    { key: 'orphans', level: 'warn', label: 'Orphans', count: c.orphans },
    { key: 'unmeasured', level: 'warn', label: 'Unread', count: c.unread },
    data.snapshots.state === 'read'
      ? { key: 'unsnapshotted', level: 'off', label: 'No snapshot', count: c.claims - c.snapshotted }
      : { key: 'unsnapshotted', level: 'unknown', label: 'Snapshots not read', count: data.snapshots.state === 'absent' ? 0 : 1, all: true },
  ];
}

/** The three kinds, each with how many there are. */
function Kinds({ data, show, pick }: { data: Overview; show: Show; pick: (s: Show) => void }): ReactNode {
  const c = data.counts;
  const kinds = [
    { key: 'all', label: 'Claims', count: c.claims, read: true, hint: `${String(c.bound)} bound · ${String(c.pending)} pending · ${String(c.lost)} lost` },
    { key: 'volumes', label: 'Volumes', count: c.volumes, read: data.volumesRead.state === 'read', hint: 'PersistentVolumes' },
    { key: 'classes', label: 'Classes', count: c.classes, read: data.classesRead.state === 'read', hint: 'StorageClasses' },
  ] as const;
  // The orphans are of the three kinds at once.
  const at = show === 'orphans' ? '' : show === 'volumes' || show === 'classes' ? show : 'all';
  return (
    <div role="group" aria-label="What to list" className="flex gap-0.5 rounded-md border border-line p-0.5">
      {kinds.map((k) => (
        <button
          key={k.key}
          type="button"
          data-kind={k.key}
          aria-pressed={at === k.key}
          title={k.read ? k.hint : 'Not read'}
          onClick={() => pick(k.key)}
          className={`rounded px-2 py-0.5 pointer-coarse:min-h-11 ${at === k.key ? 'bg-panel-2 text-fg' : 'hover:text-fg'} ${focusRing}`}
        >
          {k.label} <span className="tabular-nums">{k.read ? `${data.complete ? '' : '≥ '}${String(k.count)}` : '–'}</span>
        </button>
      ))}
    </div>
  );
}

function Answer({ cluster, data, show, pick }: { cluster: string; data: Overview; show: Show; pick: (s: Show) => void }): ReactNode {
  return (
    <>
      {data.notes.length === 0 ? null : (
        <div role="status" data-state="narrowed" className="flex flex-col gap-0.5 text-xs text-warn">
          {data.notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
        </div>
      )}

      <section aria-label="At a glance" className="flex flex-wrap items-center gap-x-5 gap-y-1 text-xs text-muted">
        <Kinds data={data} show={show} pick={pick} />
        <span data-glance="provisioned">{bytes(data.counts.provisionedBytes)} provisioned</span>
        <span className="flex items-center gap-2" data-glance="snapshots">
          Snapshots
          {data.snapshots.state === 'read' ? (
            <span className="tabular-nums" title="Ready, of all">
              {data.snapshots.ready}/{data.snapshots.total}
            </span>
          ) : (
            <SnapshotBadge snapshots={data.snapshots} />
          )}
        </span>
        {data.mountsRead.state === 'read' ? null : (
          <span className="flex items-center gap-2" data-glance="mounts">
            Mounts
            <SectionBadge section={data.mountsRead} />
          </span>
        )}
        {(data.fill.via ?? []).length === 0 ? null : (
          <span className="flex items-center gap-1" data-glance="fill">
            Fill
            <FillVia fill={data.fill} />
          </span>
        )}
        <SourceLine fill={data.fill} />
      </section>

      {show === 'orphans' ? (
        <Orphans cluster={cluster} data={data} />
      ) : show === 'volumes' ? (
        <Volumes cluster={cluster} data={data} rows={data.volumes} />
      ) : show === 'classes' ? (
        <Classes cluster={cluster} data={data} rows={data.classes} />
      ) : (
        <Claims cluster={cluster} data={data} rows={data.claims.filter((c) => passes(c, show))} />
      )}
    </>
  );
}

function Empty({ what }: { what: string }): ReactNode {
  return (
    <p role="status" data-state="empty" className="text-xs text-muted">
      {what}
    </p>
  );
}

function More({ shown, total, onMore }: { shown: number; total: number; onMore: () => void }): ReactNode {
  if (shown >= total) return null;
  return (
    <button type="button" onClick={onMore} className={`self-start ${btnSecondary}`}>
      Show more ({total - shown})
    </button>
  );
}

/** A claim's class and age leave first: the claim's own page has them. */
const ROOM = 'hidden @wide:table-cell';

/** What mounts a claim is under the claim on a tablet. */
const MOUNTED = 'hidden @4xl:table-cell';

/** On a phone a table has the name, the figures and nothing to scroll to: the
 *  other columns are under the name, or on the object's own page. */
const COLUMN = 'hidden @xl:table-cell';
const UNDER = 'block text-2xs text-muted @xl:hidden';

/** The first column takes what the others leave, and its names break there: some
 *  charts' claims have names of 70 characters, which pushed the last columns out.
 *  Its heading asks for no width, so that the font does not decide what fits. */
const FIRST = 'min-w-16 whitespace-normal wrap-anywhere @max-2xs:pr-0';
const FIRST_HEAD = 'max-w-0 truncate';

/** A name in another column takes its own width up to a cap, then breaks. */
const NAME = 'block w-max max-w-36 whitespace-normal wrap-anywhere @7xl:max-w-80';

export function Claims({ cluster, data, rows }: { cluster: string; data: Overview; rows: readonly Claim[] }): ReactNode {
  const [limit, setLimit] = useState(PAGE_ROWS);
  if (data.counts.claims === 0) return <Empty what="No claim" />;
  if (rows.length === 0) return <Empty what="No match" />;
  const drawn = rows.slice(0, limit);
  return (
    <section aria-label="Claims" className="flex flex-col gap-2">
      <div className="@container overflow-x-auto rounded-lg border border-line">
        <table className={`${TABLE} w-full`} data-rows={String(drawn.length)}>
          <thead className="bg-panel">
            <tr className={HEAD_ROW}>
              <th className={`${headCell()} ${FIRST_HEAD}`}>Claim</th>
              <th className={headCell()}>Used</th>
              <th className={headCell()}>Size</th>
              <th className={`${headCell()} ${COLUMN}`}>State</th>
              <th className={`${headCell()} ${MOUNTED}`}>Mounted by</th>
              <th className={`${headCell()} ${ROOM}`}>Class</th>
              <th className={`${headCell()} ${COLUMN}`}>Last snapshot</th>
              <th className={`${headCell()} ${ROOM}`}>Age</th>
            </tr>
          </thead>
          <tbody>
            {drawn.map((c) => (
              <tr key={`${c.namespace}/${c.name}`} className={ROW} data-claim={`${c.namespace}/${c.name}`}>
                <td className={`${bodyCell()} ${FIRST}`}>
                  <span className="flex items-center gap-2.5 @max-2xs:flex-col @max-2xs:items-start @max-2xs:gap-1">
                    <Disk share={c.fill.state === 'measured' && c.fill.percent !== undefined ? c.fill.percent / 100 : null} level={diskLevel(c)} />
                    <span className="min-w-0">
                      <Link data-name="" to={objectHref(cluster, 'persistentvolumeclaims', c.namespace, c.name)} className={`hover:underline ${focusRing}`}>
                        {c.name}
                      </Link>
                      <span className="block text-2xs text-muted">{c.namespace}</span>
                      {c.workload === undefined && c.pods.length === 0 ? null : (
                        <span data-under="" className="block text-2xs text-muted @4xl:hidden">
                          {c.workload === undefined ? c.pods[0] : `${c.workload.kind} ${c.workload.name}`}
                        </span>
                      )}
                      {/* What keeps the disk after its claim is said on a screen with no room for the class. */}
                      {c.reclaim === 'Retain' ? (
                        <span data-under="" className="hidden text-2xs @xl:block @wide:hidden">
                          Retain
                        </span>
                      ) : null}
                      {c.class === undefined && c.reclaim !== 'Retain' ? null : (
                        <span data-narrow="class" className={UNDER}>
                          {c.class}
                          {c.reclaim === 'Retain' ? <span className="text-fg">{c.class === undefined ? 'Retain' : ' · Retain'}</span> : null}
                        </span>
                      )}
                      {c.snapshot === undefined ? null : (
                        <span data-narrow="snapshot" className={UNDER}>
                          snapshot {age(c.snapshot.at, data.now)}
                        </span>
                      )}
                      <span data-narrow-state="" className="block @xl:hidden">
                        <Troubles of={troublesOf(c)} small />
                      </span>
                    </span>
                  </span>
                </td>
                <td className={`${bodyCell()} tabular-nums`}>
                  <Used fill={c.fill} />
                </td>
                <td className={`${bodyCell()} tabular-nums`} title={`requested ${bytes(c.requestedBytes)}`}>
                  {bytes(c.capacityBytes || c.requestedBytes)}
                  <span className="block text-2xs text-muted">{c.accessModes.join(' ')}</span>
                </td>
                <td className={`${bodyCell()} ${COLUMN}`}>
                  <Troubles of={troublesOf(c)} />
                </td>
                <td className={`${bodyCell()} ${MOUNTED}`}>
                  {c.workload !== undefined ? (
                    <span data-name="" title={c.pods.join(', ')} className={NAME}>
                      {c.workload.name} <span className="block text-2xs text-muted @wide:inline">{c.workload.kind}</span>
                    </span>
                  ) : c.pods.length > 0 ? (
                    <span data-name="" className={NAME}>
                      {c.pods[0]}
                    </span>
                  ) : (
                    <span className="text-muted">—</span>
                  )}
                  {c.pods.length + (c.morePods ?? 0) > 1 ? <span className="block text-2xs text-muted">{c.pods.length + (c.morePods ?? 0)} pods</span> : null}
                </td>
                <td className={`${bodyCell()} ${ROOM}`} title={c.reclaim}>
                  <span className="text-muted">{c.class ?? '—'}</span>
                  {c.reclaim === 'Retain' ? ' · Retain' : null}
                </td>
                <td className={`${bodyCell()} ${COLUMN}`}>
                  {c.snapshot === undefined ? (
                    <span className="text-muted">—</span>
                  ) : (
                    <span title={`${c.snapshot.name} · ${String(c.snapshots)} snapshots`}>
                      {age(c.snapshot.at, data.now)}
                    </span>
                  )}
                </td>
                <td className={`${bodyCell()} ${ROOM} tabular-nums text-muted`}>{age(c.created, data.now)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <More shown={drawn.length} total={rows.length} onMore={() => setLimit((n) => n + PAGE_ROWS)} />
    </section>
  );
}

export function Volumes({ cluster, data, rows }: { cluster: string; data: Overview; rows: readonly Volume[] }): ReactNode {
  const [limit, setLimit] = useState(PAGE_ROWS);
  if (data.volumesRead.state !== 'read') return <SectionBadge section={data.volumesRead} />;
  if (rows.length === 0) return <Empty what="No volume" />;
  const drawn = rows.slice(0, limit);
  return (
    <section aria-label="Volumes" className="flex flex-col gap-2">
      <div className="@container overflow-x-auto rounded-lg border border-line">
        <table className={`${TABLE} w-full`} data-rows={String(drawn.length)}>
          <thead className="bg-panel">
            <tr className={HEAD_ROW}>
              <th className={`${headCell()} ${FIRST_HEAD}`}>Volume</th>
              <th className={`${headCell()} ${COLUMN}`}>State</th>
              <th className={headCell()}>Size</th>
              <th className={`${headCell()} ${COLUMN}`}>Reclaim</th>
              <th className={`${headCell()} ${COLUMN}`}>Class</th>
              <th className={`${headCell()} ${COLUMN}`}>Claim</th>
              <th className={`${headCell()} ${COLUMN}`}>Age</th>
            </tr>
          </thead>
          <tbody>
            {drawn.map((v) => (
              <tr key={v.name} className={ROW} data-volume={v.name}>
                <td className={`${bodyCell()} ${FIRST}`}>
                  <Link data-name="" to={objectHref(cluster, 'persistentvolumes', '', v.name)} className={`hover:underline ${focusRing}`}>
                    {v.name}
                  </Link>
                  {v.driver === undefined ? null : <span className="block text-2xs text-muted">{v.driver}</span>}
                  {v.claim === undefined ? null : (
                    <span data-narrow="claim" className={UNDER}>
                      {v.claim}
                    </span>
                  )}
                  <span data-narrow="class" className={UNDER}>
                    {v.class === undefined ? null : `${v.class} · `}
                    <span className={v.reclaim === 'Retain' ? 'text-fg' : undefined}>{v.reclaim}</span>
                  </span>
                  <span data-narrow-state="" className="block @xl:hidden">
                    <Troubles of={stateOf(v.phase, v.orphan)} small />
                  </span>
                </td>
                <td className={`${bodyCell()} ${COLUMN}`}>
                  <Troubles of={stateOf(v.phase, v.orphan)} />
                </td>
                <td className={`${bodyCell()} tabular-nums`}>
                  {bytes(v.capacityBytes)}
                  <span className="block text-2xs text-muted">{v.accessModes.join(' ')}</span>
                </td>
                <td className={`${bodyCell()} ${COLUMN} ${v.reclaim === 'Retain' ? '' : 'text-muted'}`}>{v.reclaim}</td>
                <td className={`${bodyCell()} ${COLUMN}`}>{v.class ?? '—'}</td>
                <td className={`${bodyCell()} ${COLUMN}`}>
                  {v.claim === undefined ? (
                    <span className="text-muted">—</span>
                  ) : (
                    <span data-name="" className={NAME}>
                      {v.claim}
                    </span>
                  )}
                </td>
                <td className={`${bodyCell()} ${COLUMN} tabular-nums text-muted`}>{age(v.created, data.now)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <More shown={drawn.length} total={rows.length} onMore={() => setLimit((n) => n + PAGE_ROWS)} />
    </section>
  );
}

export function Classes({ cluster, data, rows }: { cluster: string; data: Overview; rows: readonly Class[] }): ReactNode {
  if (data.classesRead.state !== 'read') return <SectionBadge section={data.classesRead} />;
  if (rows.length === 0) return <Empty what="No class" />;
  return (
    <section aria-label="Classes" className="@container overflow-x-auto rounded-lg border border-line">
      <table className={`${TABLE} w-full`} data-rows={String(rows.length)}>
        <thead className="bg-panel">
          <tr className={HEAD_ROW}>
            <th className={`${headCell()} ${FIRST_HEAD}`}>Class</th>
            <th className={`${headCell()} ${COLUMN}`}>Provisioner</th>
            <th className={`${headCell()} ${COLUMN}`}>Reclaim</th>
            <th className={`${headCell()} ${COLUMN}`}>Binding</th>
            <th className={`${headCell()} ${COLUMN}`}>Claims</th>
            <th className={`${headCell()} ${COLUMN}`}>Volumes</th>
            <th className={`${headCell()} ${COLUMN}`}>Age</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((k) => (
            <tr key={k.name} className={ROW} data-class={k.name}>
              <td className={`${bodyCell()} ${FIRST}`}>
                <span className="flex flex-wrap items-center gap-1">
                  <Link data-name="" to={objectHref(cluster, 'storageclasses', '', k.name)} className={`hover:underline ${focusRing}`}>
                    {k.name}
                  </Link>
                  {k.default ? <Pill tone="info">default</Pill> : null}
                  {k.expansion ? <Pill title="allowVolumeExpansion">expand</Pill> : null}
                </span>
                <span data-narrow="class" className={UNDER}>
                  <span className="block">{k.provisioner}</span>
                  <span className="block">
                    <span className={k.reclaim === 'Retain' ? 'text-fg' : undefined}>{k.reclaim}</span> · {k.binding}
                  </span>
                  <span className="block tabular-nums">
                    {k.claims} {k.claims === 1 ? 'claim' : 'claims'} · {k.volumes} {k.volumes === 1 ? 'volume' : 'volumes'}
                  </span>
                </span>
                <Troubles of={stateOf(undefined, k.orphan)} small />
              </td>
              <td className={`${bodyCell()} ${COLUMN}`}>
                <span data-name="" className={NAME}>
                  {k.provisioner}
                </span>
              </td>
              <td className={`${bodyCell()} ${COLUMN}`}>{k.reclaim}</td>
              <td className={`${bodyCell()} ${COLUMN}`}>{k.binding}</td>
              <td className={`${bodyCell()} ${COLUMN} tabular-nums`}>{k.claims}</td>
              <td className={`${bodyCell()} ${COLUMN} tabular-nums`}>{k.volumes}</td>
              <td className={`${bodyCell()} ${COLUMN} tabular-nums text-muted`}>{age(k.created, data.now)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

/** Every orphan, by kind: the claims, the volumes, the classes. */
function Orphans({ cluster, data }: { cluster: string; data: Overview }): ReactNode {
  const claims = data.claims.filter((c) => c.orphan !== undefined);
  const volumes = data.volumes.filter((v) => v.orphan !== undefined);
  const classes = data.classes.filter((k) => k.orphan !== undefined);
  if (claims.length + volumes.length + classes.length === 0) return <Empty what="No orphan" />;
  return (
    <div className="flex flex-col gap-4" data-orphans="">
      {claims.length === 0 ? null : <Claims cluster={cluster} data={data} rows={claims} />}
      {volumes.length === 0 ? null : <Volumes cluster={cluster} data={data} rows={volumes} />}
      {classes.length === 0 ? null : <Classes cluster={cluster} data={data} rows={classes} />}
    </div>
  );
}
