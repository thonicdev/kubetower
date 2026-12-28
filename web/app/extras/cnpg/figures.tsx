import type { ReactNode } from 'react';
import { IsoScene, MAX_PLATES, Mark, deckOf, ink, rank, worst, type Level, type Stack, type Wire } from '@kubetower/ui';

import type { BackupMark, Disk, Instance, Lag, Member, Summary } from './data';
import { ago, instanceWords, seconds } from './parts';

/** Postgres' words as the six states every drawing uses, and what is drawn of a
 *  cluster and of its backups. */

const HEALTH_LEVEL: Readonly<Record<Summary['health'], Level>> = { healthy: 'ok', switchover: 'busy', progressing: 'busy', degraded: 'bad', failing: 'bad' };
const INSTANCE_LEVEL: Readonly<Record<Instance['state'], Level>> = { healthy: 'ok', replicating: 'busy', failed: 'bad', unknown: 'unknown' };
const ARCHIVE_LEVEL: Readonly<Record<Summary['archive']['state'], Level>> = { ok: 'ok', failing: 'bad', pending: 'unknown', none: 'off' };
const BACKUP_LEVEL: Readonly<Record<Summary['backup']['state'], Level>> = { ok: 'ok', late: 'warn', failing: 'bad', never: 'warn', none: 'off', unread: 'unknown' };
const CERT_LEVEL: Readonly<Record<Summary['certs']['state'], Level>> = { ok: 'ok', warn: 'warn', bad: 'bad', unknown: 'unknown' };

export const healthLevel = (s: Summary): Level => HEALTH_LEVEL[s.health];
export const instanceLevel = (i: Instance): Level => INSTANCE_LEVEL[i.state];

/** What a cluster has to say: its health, and what its archive, its backups
 *  and its certificates add. One that is not backed up says so, and is calm. */
export function clusterLevel(s: Summary): Level {
  const all = [healthLevel(s), ARCHIVE_LEVEL[s.archive.state], BACKUP_LEVEL[s.backup.state], CERT_LEVEL[s.certs.state]].filter((l) => l !== 'unknown' && l !== 'off');
  return worst(all);
}

/** What is taken of a disk, 0 to 1; null where its capacity is not the claim's. */
export const diskShare = (d: Disk | undefined): number | null => (d === undefined || !d.trustworthy || d.capacityBytes <= 0 ? null : Math.min(1, d.usedBytes / d.capacityBytes));

export function diskLevel(d: Disk | undefined): Level {
  const share = diskShare(d);
  return share === null || share < 0.8 ? 'ok' : share < 0.9 ? 'warn' : 'bad';
}

/** An instance on another timeline than its cluster's. */
export const strayed = (i: Instance, s: Summary): boolean => s.timeline !== undefined && i.timeline !== undefined && i.timeline !== 0 && i.timeline !== s.timeline;

/** The instance a switchover is promoting. */
export const promoting = (i: Instance, s: Summary): boolean => i.target === true && s.target !== s.primary;

export const memberLevel = (m: Member, s: Summary): Level => worst([instanceLevel(m), diskLevel(m.data), diskLevel(m.wal), strayed(m, s) ? 'warn' : 'ok']);

/** The primary first: the top of its tower. */
export const instances = (s: Summary): Instance[] => [...s.instances].sort((a, b) => Number(b.role === 'primary') - Number(a.role === 'primary'));

/**
 * A plate for each instance, the primary first. Those a cluster in trouble is
 * short of are outlines; and where it is in trouble with every instance said to
 * be fine, none is green: what is wrong is not known to be elsewhere.
 */
export function plates(s: Summary): Level[] {
  const said = instances(s).map(instanceLevel);
  if (healthLevel(s) !== 'bad') return said;
  const all = [...said, ...Array.from({ length: Math.min(MAX_PLATES, Math.max(0, s.expected - said.length)) }, (): Level => 'unknown')];
  return all.every((level) => level === 'ok') ? all.map(() => 'unknown') : all;
}

/** What an instance is told apart by: P, or the number its name ends with. */
export const shortName = (i: Instance, at: number): string => (i.role === 'primary' ? 'P' : (/-(\d+)$/.exec(i.name)?.[1] ?? String(at + 1)));

const MAX_REPLICAS = 7;
const PLATES = { primary: 6, replica: 3 } as const;

/**
 * The primary, what it streams to, and where its WAL is archived: the deck is
 * the cluster, and the archive stands off it. The heights are the roles; once
 * the disks are measured, ten plates are an instance's whole disk.
 */
export function ClusterScene({
  s,
  unit,
  old = false,
  members,
  lag,
  highlight,
}: {
  s: Summary;
  unit: number;
  old?: boolean;
  members?: readonly Member[];
  lag?: Lag | undefined;
  highlight?: string | undefined;
}): ReactNode {
  const measured = members?.some((m) => diskShare(m.data) !== null) === true;
  const primary = s.instances.find((i) => i.role === 'primary');
  const replicas = s.instances.filter((i) => i !== primary);
  const levelOf = (i: Instance): Level => {
    const m = measured ? members.find((each) => each.name === i.name) : undefined;
    return m === undefined ? instanceLevel(i) : memberLevel(m, s);
  };
  // The replicas in the worst state are never the ones left out.
  const ranked = replicas.length <= MAX_REPLICAS ? replicas : [...replicas].sort((a, b) => rank(levelOf(a)) - rank(levelOf(b)));
  const shown = ranked.slice(0, MAX_REPLICAS);
  const left = ranked.slice(MAX_REPLICAS);
  const one = (i: Instance, gx: number, gy: number, n: number): Stack => {
    const m = measured ? members.find((each) => each.name === i.name) : undefined;
    const share = diskShare(m?.data);
    const plates = measured ? 10 : PLATES[i.role];
    return {
      key: i.name,
      gx,
      gy,
      level: levelOf(i),
      plates,
      filled: measured ? (share === null ? null : share === 0 ? 0 : Math.max(1, Math.round(share * 10))) : i.state === 'unknown' ? null : plates,
      size: i.role === 'primary' ? 0.95 : 0.8,
      top: shortName(i, n),
      ring: highlight === undefined ? promoting(i, s) : i.name === highlight,
      title: `${i.name}: ${instanceWords(i)}${i.timeline === undefined ? '' : `, timeline ${String(i.timeline)}`}`,
    };
  };
  const spread = shown.length < 3 ? 3.6 : 2.4;
  const stacks: Stack[] = [
    ...(primary === undefined ? [] : [one(primary, 0, 0, 0)]),
    ...shown.map((r, n) => one(r, 2.7, (n - (shown.length - 1) / 2) * spread, n + 1)),
  ];
  // An empty deck: the operator has named no instance yet.
  if (stacks.length === 0) stacks.push({ key: '', gx: 0, gy: 0, level: 'unknown', plates: PLATES.replica, filled: 0 });
  const decks = [deckOf(stacks, healthLevel(s), 1.25)];
  const wires: Wire[] =
    primary === undefined
      ? []
      : shown.map((r) => {
          const row = lag?.replicas.find((l) => l.name === r.name);
          return {
            key: r.name,
            from: primary.name,
            to: r.name,
            level: promoting(r, s) ? 'busy' : instanceLevel(r),
            title: lag === undefined ? `${r.name}: ${instanceWords(r)}` : row === undefined ? `${r.name} is not in the primary's replication list` : row.replay === undefined ? 'Replay lag not measured: nothing was replayed lately' : `Replay lag ${seconds(row.replay)}`,
            text: lag === undefined ? undefined : row?.replay === undefined ? '—' : seconds(row.replay),
          };
        });
  const archive = ARCHIVE_LEVEL[s.archive.state];
  if (archive !== 'off' && primary !== undefined) {
    const title = `WAL archive: ${s.archive.message ?? s.archive.state}`;
    stacks.push({ key: 'archive', gx: -3.1, gy: 0, level: archive, plates: 2, filled: archive === 'unknown' ? null : 2, size: 0.62, title });
    wires.push({ key: 'archive', from: primary.name, to: 'archive', level: archive, title });
  }
  const said = `Topology: ${s.instances.map(instanceWords).join('; ')}${archive === 'off' ? '' : `; WAL archive ${s.archive.state}`}`;
  const scene = <IsoScene label={said} stacks={stacks} decks={decks} wires={wires} unit={unit} old={old} />;
  if (left.length === 0) return scene;
  const level = worst(left.map(levelOf));
  return (
    <span className="flex min-w-0 flex-col items-center gap-1">
      {scene}
      <span className="flex items-center gap-1 text-xs text-muted" title={left.map((i) => `${i.name}: ${instanceWords(i)}`).join('\n')} data-left-out={left.length}>
        {level === 'ok' ? null : <Mark level={level} size={11} />}+{left.length} {left.length === 1 ? 'replica' : 'replicas'}
      </span>
    </span>
  );
}

/** One line on a cluster: its operator's reason, or its phase and who it is about. */
export function clusterSays(s: Summary): string {
  if (s.phaseReason !== undefined && s.phaseReason !== '') return s.phaseReason;
  const failed = s.instances.filter((i) => i.state === 'failed').map((i) => i.name);
  return failed.length > 0 ? `${failed.join(', ')} failed` : s.phase;
}

// --- the backups of a month ---------------------------------------------------

const DAY = 86_400_000;
const FAILED: ReadonlySet<string> = new Set(['failed', 'walArchivingFailing', 'invalid backup definition']);

export const phaseLevel = (phase: string): Level => (phase === 'completed' ? 'ok' : FAILED.has(phase) ? 'bad' : ['running', 'started', 'finalizing'].includes(phase) ? 'busy' : 'unknown');

const timeOf = (m: BackupMark): number => Date.parse(m.stoppedAt ?? m.startedAt ?? m.createdAt ?? '');

function Plate({ b }: { b: BackupMark }): ReactNode {
  const level = phaseLevel(b.phase);
  const known = level !== 'unknown';
  return <span className={`min-h-0 w-full flex-1 rounded-xs ${known ? '' : 'border border-dashed border-muted'}`} style={known ? { background: ink(level) } : undefined} data-mark={b.phase} data-level={level} />;
}

/** Thirty times 24 h, the last at the right: a plate for each backup taken in
 *  them, and an outline where none was. Where they were not `read` whole, an
 *  outline says nothing. */
export function BackupDays({ backups, now, days = 30, old = false, read = true }: { backups: readonly BackupMark[]; now: number; days?: number; old?: boolean; read?: boolean }): ReactNode {
  const slots = Array.from({ length: days }, (): BackupMark[] => []);
  for (const b of backups) {
    // Up to an hour ahead is a clock that differs, not another day.
    const age = Math.max(0, now - timeOf(b));
    if (timeOf(b) <= now + DAY / 24) slots[days - 1 - Math.floor(age / DAY)]?.push(b);
  }
  const drawn = slots.reduce((n, list) => n + list.length, 0);
  const older = backups.length - drawn;
  return (
    <figure className={`flex flex-col gap-1.5 ${old ? 'opacity-60 grayscale' : ''}`} data-backup-days={drawn}>
      <ol className="flex h-16 items-end gap-0.5 sm:gap-1" aria-label={`${String(drawn)} backups in the last ${String(days)} days${older > 0 ? `, ${String(older)} older` : ''}${read ? '' : ', not all read'}`}>
        {slots.map((list, i) => {
          const ago24 = days - 1 - i;
          const when = ago24 === 0 ? 'Last 24 h' : `${String(ago24)} d ago`;
          const said = list.length === 0 ? (read ? 'no backup' : 'not read') : list.map((b) => `${b.name}: ${b.phase}${b.error === undefined ? '' : ` - ${b.error}`}`).join('\n');
          const mark = worst(list.map((b) => phaseLevel(b.phase)));
          return (
            <li key={when} title={`${when}\n${said}`} className="flex min-w-0 flex-1 flex-col items-center gap-1">
              <span className="sr-only">{`${when}: ${said}`}</span>
              {list.length === 0 || mark === 'ok' ? null : <Mark level={mark} size={12} />}
              {list.length === 0 ? (
                <span className="h-10 w-full rounded-xs border border-dashed border-line" />
              ) : (
                <span className="flex h-10 w-full flex-col gap-px">
                  {list.map((b) => (
                    <Plate key={b.name} b={b} />
                  ))}
                </span>
              )}
            </li>
          );
        })}
      </ol>
      <figcaption className="flex justify-between text-2xs text-muted">
        <span>−{days} d</span>
        {drawn > 0 && read ? null : <span>{read ? `No backup in ${String(days)} d` : drawn > 0 ? 'Not all read' : 'Not read'}</span>}
        <span>now</span>
      </figcaption>
    </figure>
  );
}

/** The last success, short: "backup 3 h ago". */
export function backupSays(s: Summary, now: number): string {
  switch (s.backup.state) {
    case 'none':
      return 'not backed up';
    case 'never':
      return 'no backup yet';
    case 'unread':
      return 'backups not read';
    case 'failing':
      return 'backup failed';
    default:
      return `backup ${ago(s.backup.lastSuccess, now)}`;
  }
}
