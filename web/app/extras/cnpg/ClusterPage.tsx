import { useRef, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useLocation, useNavigate, useParams } from 'react-router';
import { BackArrow, CopyButton, Mark, OldAnswer, Pending, Pill, Tower, ink, trail, useDeclarePageFacts } from '@kubetower/ui';

import { PAGE_PATH, backupsRead, clusterQuery, lagQuery, type Command, type Detail, type Disk, type Lag, type Member, type Summary } from './data';
import {
  ArchivePill,
  BackupPill,
  Bar,
  CertPill,
  HEALTH_LABEL,
  ago,
  bytes,
  instanceWords,
  major,
  until,
} from './parts';
import { Database } from './Database';
import { BackupDays, diskLevel, diskShare, healthLevel, memberLevel, phaseLevel, plates, promoting, shortName, strayed } from './figures';
import { LagButton, LagFigures, LagState } from './Lag';
import { Problem } from './states';

/**
 * One CloudNativePG cluster: its instances, a line each, and their disks,
 * its backups on a timeline, its certificates, its promotions, and what
 * names it. From `GET /x/{cluster}/cnpg/clusters/{namespace}/{name}`.
 */
export function ClusterPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  useDeclarePageFacts(trail({ label: 'Postgres (CNPG)', to: `/c/${encodeURIComponent(cluster)}/${PAGE_PATH}` }, { label: namespace }, { label: name }));
  const query = useQuery(clusterQuery(cluster, namespace, name));
  return (
    <div className="flex flex-col gap-3 p-4" data-cnpg-cluster="" aria-busy={query.isFetching}>
      <OldAnswer query={query} />
      {query.data !== undefined ? (
        <ClusterView detail={query.data} cluster={cluster} back={<Back cluster={cluster} />} old={query.isError} />
      ) : query.isError ? (
        <Problem error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <Pending what="this Postgres cluster" />
      )}
    </div>
  );
}

/**
 * The way back to the list, as the Redis viewer's: the step back in this tab
 * when the page was opened from the console - so the list comes back with
 * its filter - and a link to the list when the page was the tab's first.
 */
function Back({ cluster }: { cluster: string }): ReactNode {
  const navigate = useNavigate();
  const arrival = useLocation().key;
  const [inConsole] = useState(() => {
    const idx: unknown = (window.history.state as { idx?: unknown } | null)?.idx;
    return typeof idx === 'number' ? idx > 0 : arrival !== 'default';
  });
  return inConsole ? (
    <BackArrow onClick={() => void navigate(-1)} data-back="" />
  ) : (
    <BackArrow to={`/c/${encodeURIComponent(cluster)}/${PAGE_PATH}`} label="Back to Postgres (CNPG)" data-back="" />
  );
}

const SECTION = 'flex min-w-0 flex-col gap-2 rounded-lg border border-line bg-panel p-3';
const HEADING = 'text-sm font-medium';

export function ClusterView({
  detail: d,
  cluster,
  highlight,
  compact = false,
  back,
  old = false,
}: {
  detail: Detail;
  cluster: string;
  highlight?: string | undefined;
  compact?: boolean;
  /** The way back to the list, before the title: on the page only. */
  back?: ReactNode;
  /** From an answer whose refresh failed. */
  old?: boolean;
}): ReactNode {
  const s = d.summary;
  const now = Date.parse(d.now);
  const version = major(s.image);
  const [lagOn, setLagOn] = useState(false);
  const lag = useQuery({ ...lagQuery(cluster, s.namespace, s.name), enabled: lagOn });
  return (
    <>
      <header className="flex items-start gap-2.5">
        {back}
        <Tower plates={plates(s, d.members)} old={old} />
        <div className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-0.5 self-center text-xs text-muted">
          <h1 className={`min-w-0 font-medium wrap-anywhere text-fg ${compact ? 'text-base' : 'text-xl'}`}>{s.name}</h1>
          <span className="wrap-anywhere">{s.namespace}</span>
          <span className={s.health === 'healthy' ? undefined : 'font-semibold text-fg'} title={s.phase} data-health={s.health}>
            {s.health === 'healthy' ? null : (
              <span className="mr-1.5 inline-block align-middle">
                <Mark level={healthLevel(s)} size={12} />
              </span>
            )}
            {HEALTH_LABEL[s.health]}
          </span>
          {s.health === 'healthy' ? null : <span className="wrap-anywhere">{s.phase}</span>}
          <span className="text-fg tabular-nums" title={`${String(s.ready)} of ${String(s.expected)} instances ready`}>{`${String(s.ready)}/${String(s.expected)} ready`}</span>
          {version === undefined ? null : <span>PostgreSQL {version}</span>}
          {d.writeService === undefined ? null : <span className="wrap-anywhere">write {d.writeService}</span>}
          {d.readService === undefined ? null : <span className="wrap-anywhere">read {d.readService}</span>}
        </div>
      </header>
      {s.phaseReason !== undefined && s.phaseReason !== '' ? <p className="text-sm">{s.phaseReason}</p> : null}

      <section className="@container overflow-hidden rounded-lg border border-line bg-panel" aria-label="Instances" data-lag={!lagOn ? undefined : lag.isError ? 'failed' : lag.data !== undefined ? 'read' : 'reading'}>
        <div className="flex min-h-9 flex-wrap items-center justify-between gap-x-3 gap-y-1 border-b border-line px-3 py-1">
          <h2 className={`${HEADING} flex items-center gap-3`}>
            Instances
            {(s.nodesUsed ?? 0) === 1 && s.expected > 1 ? (
              <span className="flex items-center gap-1.5 text-xs" title="Every instance runs on one node: losing it loses them all.">
                <Mark level="warn" size={11} />
                one node
              </span>
            ) : null}
          </h2>
          {compact || s.expected < 2 ? null : (
            <LagButton
              lag={lag}
              started={lagOn}
              onRead={() => {
                if (lagOn) void lag.refetch();
                else setLagOn(true);
              }}
            />
          )}
        </div>
        {lagOn ? <LagState lag={lag} /> : null}
        <Members members={d.members} s={s} note={d.diskNote} highlight={highlight} lag={lag.data} />
      </section>

      <div className={compact ? 'flex flex-col gap-3' : 'grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]'}>
        <section className={SECTION} aria-label="Backups">
          <h2 className={HEADING}>Backups</h2>
          <div className="flex flex-wrap gap-1">
            <BackupPill s={s} now={now} />
            <ArchivePill s={s} />
            {s.backup.scheduled > 0 ? <Pill neutral="muted">{`${String(s.backup.scheduled)} scheduled`}</Pill> : null}
          </div>
          <BackupDays backups={d.backups} now={now} old={old} read={backupsRead(d.sources)} />
          {d.scheduled.length > 0 ? (
            <ul className="flex flex-col gap-0.5 text-xs">
              {d.scheduled.map((sc) => (
                <li key={sc.name} className="flex flex-wrap gap-2">
                  <span className="font-medium">{sc.name}</span>
                  <code className="text-muted">{sc.schedule}</code>
                  {sc.suspended ? <Pill tone="warn">suspended</Pill> : null}
                  {sc.last === undefined ? null : <span className="text-muted">last {ago(sc.last, now)}</span>}
                </li>
              ))}
            </ul>
          ) : null}
          {d.backups.length > 0 ? (
            <ul className="flex flex-col gap-0.5 text-xs" data-backups="">
              {d.backups.slice(0, 8).map((b) => (
                <li key={b.name} className="flex min-w-0 flex-wrap items-center gap-2">
                  <Pill tone={phaseLevel(b.phase) === 'bad' ? 'bad' : undefined} neutral="muted">{b.phase}</Pill>
                  <span className="min-w-0 wrap-anywhere">{b.name}</span>
                  <span className="text-muted">{ago(b.stoppedAt ?? b.startedAt ?? b.createdAt, now)}</span>
                  {b.error === undefined ? null : <span className="min-w-0 text-bad wrap-anywhere">{b.error}</span>}
                </li>
              ))}
            </ul>
          ) : null}
        </section>

        <section className={SECTION} aria-label="Certificates">
          <h2 className={HEADING}>Certificates</h2>
          <div className="flex flex-wrap gap-1">
            <CertPill s={s} now={now} />
          </div>
          {s.certs.list.length === 0 ? <p className="text-xs text-muted">No expiry reported</p> : null}
          {s.certs.list.map((c) => {
            const left = Math.max(0, (Date.parse(c.expiresAt) - now) / 86_400_000);
            return <Bar key={c.secret} used={90 - Math.min(90, left)} total={90} warnAt={83 / 90} badAt={1} label={`${c.secret} - expires ${until(c.expiresAt, now)}`} />;
          })}
        </section>
      </div>

      {compact ? null : <Database cluster={cluster} namespace={s.namespace} name={s.name} databases={d.databases} sources={d.sources} />}

      <div className={compact ? 'flex flex-col gap-3' : 'grid grid-cols-1 gap-3 xl:grid-cols-2'}>
        <section className={SECTION} aria-label="Promotions">
          <h2 className={HEADING}>Switchovers and failovers</h2>
          <div className="flex flex-wrap gap-1 text-xs" data-promotions="">
            <Pill neutral="muted">{`timeline ${String(s.timeline ?? '?')}`}</Pill>
            {s.timeline === undefined || s.timeline < 1 ? null : (
              <Pill neutral="muted" title="At least: counted from the timeline since the cluster was created">
                {`${String(s.timeline - 1)} promotion${s.timeline - 1 === 1 ? '' : 's'}`}
              </Pill>
            )}
            {s.promotedAt === undefined ? null : <Pill neutral="muted">{`last ${ago(s.promotedAt, now)}`}</Pill>}
          </div>
          {d.events.length === 0 ? (
            <p className="text-xs text-muted" title="The API server keeps Events an hour by default.">
              No recent events
            </p>
          ) : (
            <ol className="flex flex-col gap-1 text-xs" data-events="">
              {d.events.map((e, i) => (
                <li key={`${e.reason ?? ''}-${String(i)}`} className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
                  <span className="shrink-0 text-muted tabular-nums">{ago(e.at, now)}</span>
                  <Pill tone={e.type === 'Warning' ? 'warn' : undefined} neutral="muted">
                    {e.reason ?? 'Event'}
                  </Pill>
                  <span className="min-w-0 wrap-anywhere" title={e.message}>
                    {e.message}
                  </span>
                </li>
              ))}
            </ol>
          )}
        </section>

        <section className={SECTION} aria-label="Poolers and declared objects">
          <h2 className={HEADING}>Poolers, databases, publications</h2>
          {d.poolers.length === 0 && d.declared.length === 0 ? <p className="text-xs text-muted">None</p> : null}
          <ul className="flex flex-col gap-1 text-xs">
            {d.poolers.map((p) => (
              <li key={`p-${p.name}`} className="flex flex-wrap items-center gap-2">
                <Pill tone={p.phase === 'failed' ? 'bad' : p.phase === 'inactive' ? 'warn' : undefined}>{p.phase ?? 'no phase'}</Pill>
                <span className="font-medium">Pooler {p.name}</span>
                <span className="text-muted">
                  {p.type ?? ''} · {String(p.instances)} pgbouncer
                </span>
                {p.reason === undefined || p.reason === '' ? null : <span className="text-warn">{p.reason}</span>}
              </li>
            ))}
            {d.declared.map((o) => (
              <li key={`${o.kind}-${o.name}`} className="flex flex-wrap items-center gap-2">
                <Pill tone={o.applied === false ? 'bad' : undefined}>{o.applied === true ? 'applied' : o.applied === false ? 'not applied' : 'pending'}</Pill>
                <span className="font-medium">
                  {o.kind} {o.pgName ?? o.name}
                </span>
                {o.message === undefined || o.message === '' ? null : <span className="text-muted">{o.message}</span>}
              </li>
            ))}
          </ul>
        </section>
      </div>

      {compact ? null : (
        <section className={SECTION} aria-label="Conditions">
          <h2 className={HEADING}>Conditions</h2>
          <ul className="flex flex-col gap-0.5 text-xs">
            {d.conditions.map((c) => (
              <li key={c.type} className="flex flex-wrap gap-2">
                <Pill tone={c.status === 'False' ? 'bad' : undefined}>{c.type}</Pill>
                <span className="text-muted">{c.reason}</span>
                <span>{c.message}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
      {compact || d.commands.length === 0 ? null : <Commands commands={d.commands} />}
      {compact ? (
        <Link className="text-xs text-accent hover:underline" to={`/c/${encodeURIComponent(cluster)}/${PAGE_PATH}/clusters/${encodeURIComponent(s.namespace)}/${encodeURIComponent(s.name)}`}>
          Open the cluster&apos;s page
        </Link>
      ) : null}
    </>
  );
}

/** A line for each instance: what it is and does, its node, its disks, and its
 *  lag once read. A standby the primary streams to and the operator did not name
 *  has a line too. */
function Members({ members, s, note, highlight, lag }: { members: readonly Member[]; s: Summary; note?: string | undefined; highlight?: string | undefined; lag?: Lag | undefined }): ReactNode {
  const others = (lag?.replicas ?? []).filter((r) => !members.some((m) => m.name === r.name));
  return (
    <>
      <ul className="flex flex-col divide-y divide-line/50" data-members="">
        {members.map((m, n) => (
          <Row key={m.name} m={m} n={n} s={s} ringed={highlight === m.name} lag={lag} />
        ))}
        {others.map((r) => (
          <li key={r.name} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 px-3 py-1.5 text-xs">
            <span className="min-w-0 text-sm font-medium wrap-anywhere">{r.name}</span>
            <LagFigures r={r} />
          </li>
        ))}
      </ul>
      {note === undefined || note === '' ? null : (
        <p className="border-t border-line/50 px-3 py-1.5 text-2xs text-warn" title={note}>
          {note.split(':')[0]}
        </p>
      )}
    </>
  );
}

/** On most phones, in the console, the disk goes under the name: beside it, a name is cut inside a word. */
const ROW = 'grid grid-cols-[calc(var(--spacing)*6)_minmax(0,1fr)_calc(var(--spacing)*34)] items-center gap-x-3 gap-y-0.5 px-3 py-1.5 text-xs text-muted @max-2xs:grid-cols-[calc(var(--spacing)*6)_minmax(0,1fr)]';
const WIDE = '@2xl:grid-cols-[calc(var(--spacing)*6)_minmax(0,1.4fr)_minmax(0,1.7fr)_minmax(0,0.9fr)_calc(var(--spacing)*22)_calc(var(--spacing)*34)]';

function Row({ m, n, s, ringed, lag }: { m: Member; n: number; s: Summary; ringed: boolean; lag: Lag | undefined }): ReactNode {
  const level = memberLevel(m, s);
  const read = lag?.replicas.find((r) => r.name === m.name);
  return (
    <li className={`${ROW} ${WIDE}`} data-member={m.name} data-level={level}>
      <span
        className={`grid size-5 place-items-center rounded text-2xs font-bold ${m.role === 'primary' ? 'bg-deck text-plate-ink-dark' : 'bg-panel-2 text-fg'} ${ringed ? 'outline-2 outline-offset-2 outline-fg' : ''}`}
        aria-hidden="true"
      >
        {shortName(m, n)}
      </span>
      <span className="min-w-0 text-sm font-medium wrap-anywhere text-fg">{m.name}</span>
      <span className="flex min-w-0 flex-col gap-0.5 @max-2xl:order-1 @max-2xl:col-span-2 @max-2xl:col-start-2 @max-2xs:col-start-2 @max-2xs:col-end-3">
        <span className="flex min-w-0 items-start gap-1.5">
          {level === 'ok' ? null : (
            <span className="flex h-4 shrink-0 items-center">
              <Mark level={level} size={11} />
            </span>
          )}
          <span className="min-w-0 wrap-anywhere">
            {words(m)}
            {promoting(m, s) ? <span className="text-fg"> · promoting</span> : null}
            {strayed(m, s) ? <span className="text-fg" title={`The cluster is on timeline ${String(s.timeline)}`}>{` · timeline ${String(m.timeline)}`}</span> : null}
          </span>
        </span>
        {read !== undefined ? <LagFigures r={read} /> : lag !== undefined && lag.replicas.length > 0 && m.role !== 'primary' ? <span title="It is not in the primary's replication list">lag —</span> : null}
      </span>
      <span className="min-w-0 wrap-anywhere @max-2xl:order-2 @max-2xl:col-start-2">{m.pod === undefined ? 'no pod' : m.pod.node}</span>
      <Meter data={m.data} />
      <Sizes data={m.data} wal={m.wal} />
    </li>
  );
}

/** What an instance is and does, and what its pod adds where it is not running well. */
function words(m: Member): string {
  const p = m.pod;
  return [
    instanceWords(m),
    ...(p === undefined || (p.ready && p.phase === 'Running') ? [] : [p.ready ? 'ready' : 'not ready', p.phase]),
    ...(p === undefined || p.restarts === 0 ? [] : [`${String(p.restarts)} restart${p.restarts === 1 ? '' : 's'}`]),
    ...(p?.roleLabel === undefined || p.roleLabel === '' || p.roleLabel === m.role ? [] : [`labeled ${p.roleLabel}`]),
  ].join(' · ');
}

/** The share of the data disk; a dash and an empty outline where it is not known. */
function Meter({ data }: { data?: Disk | undefined }): ReactNode {
  const share = diskShare(data);
  return (
    <span className="flex items-center gap-2 @max-2xs:order-3 @max-2xs:col-start-2" title={share === null ? 'Not measured' : 'Of its data disk'} data-meter={share === null ? 'unknown' : String(Math.round(share * 100))}>
      <span className={`h-1.5 min-w-0 flex-1 overflow-hidden rounded-full ${share === null ? 'border border-dashed border-line' : 'bg-panel-2'}`} aria-hidden="true">
        {share === null ? null : <span className="block h-full rounded-full" style={{ width: `${String(share * 100)}%`, background: ink(diskLevel(data)) }} />}
      </span>
      <span className="w-9 text-right text-fg tabular-nums">{share === null ? '—' : `${String(Math.round(share * 100))}%`}</span>
    </span>
  );
}

function Sizes({ data, wal }: { data?: Disk | undefined; wal?: Disk | undefined }): ReactNode {
  return (
    <span className="flex min-w-0 flex-col items-end text-2xs tabular-nums @max-2xl:order-3 @max-2xs:col-start-2 @max-2xs:items-start">
      {data === undefined ? null : (
        <span title={data.trustworthy ? undefined : "The filesystem's capacity is not the claim's: a network share's whole size."} data-disk="data">
          {data.trustworthy ? `${bytes(data.usedBytes)} / ${bytes(data.capacityBytes)}` : bytes(data.usedBytes)}
        </span>
      )}
      {wal === undefined ? null : (
        <span className="flex items-center gap-1 text-right" data-disk="wal">
          {diskLevel(wal) === 'ok' ? null : <Mark level={diskLevel(wal)} size={11} />}
          {`WAL ${bytes(wal.usedBytes)}${wal.trustworthy ? ` / ${bytes(wal.capacityBytes)}` : ''}`}
        </span>
      )}
    </span>
  );
}

const ACT_LABEL: Record<Command['act'], string> = { backup: 'Back up now', restart: 'Restart', reload: 'Reload', promote: 'Promote' };

/**
 * The `kubectl cnpg` lines for the usual acts on this cluster, to copy.
 * Nothing here sends a request: a button copies text.
 */
function Commands({ commands }: { commands: readonly Command[] }): ReactNode {
  return (
    <section className={`${SECTION} @container`} aria-label="Commands" data-commands="">
      <h2 className={HEADING} title="Copied, never run by KubeTower">
        Commands
      </h2>
      <ul className="flex flex-col gap-1">
        {commands.map((c) => (
          <CommandRow key={c.line} command={c} />
        ))}
      </ul>
    </section>
  );
}

function CommandRow({ command: c }: { command: Command }): ReactNode {
  const block = useRef<HTMLElement>(null);
  return (
    <li className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 text-xs @lg:grid-cols-[calc(var(--spacing)*44)_minmax(0,1fr)_auto]" data-command={c.act}>
      <span className="col-span-2 truncate @lg:col-span-1">
        <Pill neutral="muted">{c.instance === undefined ? ACT_LABEL[c.act] : `${ACT_LABEL[c.act]} ${c.instance}`}</Pill>
      </span>
      <code ref={block} className="min-w-0 font-mono text-2xs wrap-anywhere select-all" title={c.line}>
        {c.line}
      </code>
      <CopyButton value={c.line} label="Copy" selectRef={block} />
    </li>
  );
}
