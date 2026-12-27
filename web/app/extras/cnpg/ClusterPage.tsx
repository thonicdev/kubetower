import { useRef, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useLocation, useNavigate, useParams } from 'react-router';
import { BackArrow, CopyButton, Mark, OldAnswer, Pending, Pill, trail, useDeclarePageFacts } from '@kubetower/ui';

import { PAGE_PATH, backupsRead, clusterQuery, lagQuery, type Command, type Detail, type Disk, type Member, type Summary } from './data';
import {
  ArchivePill,
  BackupPill,
  Bar,
  CertPill,
  HealthPill,
  ago,
  bytes,
  instanceWords,
  major,
  until,
} from './parts';
import { Database } from './Database';
import { BackupDays, ClusterScene, diskLevel, diskShare, healthLevel, memberLevel, phaseLevel, promoting, shortName, strayed } from './figures';
import { LagBar } from './Lag';
import { Problem } from './states';

/**
 * One CloudNativePG cluster: its topology, its instances and their disks,
 * its backups on a timeline, its certificates, its promotions, and what
 * names it. From `GET /x/{cluster}/cnpg/clusters/{namespace}/{name}`.
 */
export function ClusterPage(): ReactNode {
  const { cluster = '', namespace = '', name = '' } = useParams<{ cluster: string; namespace: string; name: string }>();
  useDeclarePageFacts(trail({ label: 'Postgres (CNPG)', to: `/c/${encodeURIComponent(cluster)}/${PAGE_PATH}` }, { label: namespace }, { label: name }));
  const query = useQuery(clusterQuery(cluster, namespace, name));
  return (
    <div className="flex flex-col gap-5 p-4" data-cnpg-cluster="" aria-busy={query.isFetching}>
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

const SECTION = 'flex min-w-0 flex-col gap-3 rounded-2xl border border-line bg-panel p-4';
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
      <header className="flex items-start gap-3">
        {back}
        <div className="flex min-w-0 flex-col gap-1.5">
          <h1 className={`flex min-w-0 items-center gap-3 font-semibold ${compact ? 'text-lg' : 'text-2xl sm:text-3xl'}`}>
            <Mark level={healthLevel(s)} size={compact ? 16 : 22} />
            <span className="min-w-0 wrap-anywhere">{s.name}</span>
          </h1>
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted">
            <HealthPill s={s} />
            <Pill neutral="muted" title={`${String(s.ready)} of ${String(s.expected)} instances ready`}>
              {`${String(s.ready)}/${String(s.expected)} ready`}
            </Pill>
            {version === undefined ? null : <Pill neutral="muted">PostgreSQL {version}</Pill>}
            <span>{s.namespace}</span>
            <span>· {s.phase}</span>
            {d.writeService === undefined ? null : <span>· write {d.writeService}</span>}
            {d.readService === undefined ? null : <span>· read {d.readService}</span>}
          </div>
        </div>
      </header>
      {s.phaseReason !== undefined && s.phaseReason !== '' ? <p className="text-sm">{s.phaseReason}</p> : null}

      <section className={`${SECTION} @container`} aria-label="Topology">
        <h2 className={`${HEADING} flex flex-wrap items-center gap-2`}>
          Primary and replicas
          {(s.nodesUsed ?? 0) === 1 && s.expected > 1 ? (
            <Pill tone="warn" title="Every instance runs on one node: losing it loses them all.">
              one node
            </Pill>
          ) : null}
        </h2>
        <div className="grid min-w-0 items-center gap-x-6 gap-y-3 @3xl:grid-cols-2">
          <div className="flex min-w-0 justify-center" data-topology={compact ? 'small' : 'large'}>
            <ClusterScene s={s} unit={compact ? 20 : 32} old={old} label members={d.members} lag={lag.data} highlight={highlight} />
          </div>
          <Members members={d.members} s={s} note={d.diskNote} highlight={highlight} />
        </div>
        {compact || s.expected < 2 ? null : (
          <LagBar
            lag={lag}
            started={lagOn}
            onRead={() => {
              if (lagOn) void lag.refetch();
              else setLagOn(true);
            }}
          />
        )}
      </section>

      <div className={compact ? 'flex flex-col gap-4' : 'grid grid-cols-1 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]'}>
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

      <div className={compact ? 'flex flex-col gap-4' : 'grid grid-cols-1 gap-4 xl:grid-cols-2'}>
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

function Members({ members, s, note, highlight }: { members: readonly Member[]; s: Summary; note?: string | undefined; highlight?: string | undefined }): ReactNode {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <ul className="flex flex-col divide-y divide-line" data-members="">
        {members.map((m, n) => (
          <li key={m.name} className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-1 py-2.5 @md:grid-cols-[auto_minmax(0,1fr)_auto]" data-member={m.name} data-level={memberLevel(m, s)}>
            <span
              className={`grid size-8 place-items-center rounded-lg text-sm font-bold ${m.role === 'primary' ? 'bg-deck text-plate-ink-dark' : 'bg-panel-2'} ${highlight === m.name ? 'outline-2 outline-offset-2 outline-fg' : ''}`}
              aria-hidden="true"
            >
              {shortName(m, n)}
            </span>
            <span className="flex min-w-0 flex-col gap-0.5">
              <span className="flex min-w-0 items-center gap-2 text-base font-semibold">
                <span className="line-clamp-2 min-w-0 wrap-anywhere" title={m.name}>
                  {m.name}
                </span>
                {memberLevel(m, s) === 'ok' ? null : <Mark level={memberLevel(m, s)} />}
              </span>
              <span className="text-xs wrap-anywhere text-muted">
                {instanceWords(m)}
                {m.pod === undefined
                  ? ' · no pod'
                  : `${m.pod.ready && m.pod.phase === 'Running' ? '' : ` · ${m.pod.ready ? 'ready' : 'not ready'} · ${m.pod.phase}`}${m.pod.restarts > 0 ? ` · ${String(m.pod.restarts)} restart${m.pod.restarts === 1 ? '' : 's'}` : ''}${m.pod.node === undefined ? '' : ` · ${m.pod.node}`}${m.pod.roleLabel !== undefined && m.pod.roleLabel !== '' && m.pod.roleLabel !== m.role ? ` · labeled ${m.pod.roleLabel}` : ''}`}
              </span>
              {strayed(m, s) || promoting(m, s) ? (
                <span className="flex flex-wrap gap-1">
                  {promoting(m, s) ? <Pill tone="info">promoting</Pill> : null}
                  {strayed(m, s) ? (
                    <Pill tone="warn" title={`The cluster is on timeline ${String(s.timeline)}`}>
                      {`timeline ${String(m.timeline)}`}
                    </Pill>
                  ) : null}
                </span>
              ) : null}
            </span>
            <Disks data={m.data} wal={m.wal} />
          </li>
        ))}
      </ul>
      {note === undefined || note === '' ? null : (
        <p className="text-2xs text-warn" title={note}>
          {note.split(':')[0]}
        </p>
      )}
    </div>
  );
}

function Disks({ data, wal }: { data?: Disk | undefined; wal?: Disk | undefined }): ReactNode {
  const share = diskShare(data);
  return (
    <span className="col-start-2 flex flex-wrap items-baseline gap-x-3 text-2xs text-muted tabular-nums @md:col-start-3 @md:flex-col @md:items-end">
      <span className="text-xl font-semibold text-fg" title={share === null ? 'Not measured' : 'Of its data disk'}>
        {share === null ? '—' : `${String(Math.round(share * 100))}%`}
      </span>
      {data === undefined ? null : (
        <span title={data.trustworthy ? undefined : "The filesystem's capacity is not the claim's: a network share's whole size."} data-disk="data">
          {data.trustworthy ? `${bytes(data.usedBytes)} / ${bytes(data.capacityBytes)}` : bytes(data.usedBytes)}
        </span>
      )}
      {wal === undefined ? null : (
        <span className="flex items-center gap-1" data-disk="wal">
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
