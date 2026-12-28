import type { ReactNode } from 'react';
import { MAX_PLATES, Mark, ink, rank, worst, type Level } from '@kubetower/ui';

import type { BackupMark, Disk, Instance, Member, Summary } from './data';
import { ago } from './parts';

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
 * A plate for each instance, the primary first; its disks count once they are
 * measured. Those a cluster in trouble is short of are outlines; and where it is
 * in trouble with every instance said to be fine, none is green: what is wrong
 * is not known to be elsewhere.
 */
export function plates(s: Summary, members: readonly Member[] = []): Level[] {
  const said = instances(s).map((i) => {
    const m = members.find((each) => each.name === i.name);
    return m === undefined ? instanceLevel(i) : memberLevel(m, s);
  });
  if (healthLevel(s) !== 'bad') return said;
  const all = [...said, ...Array.from({ length: Math.min(MAX_PLATES, Math.max(0, s.expected - said.length)) }, (): Level => 'unknown')];
  return all.every((level) => level === 'ok') ? all.map(() => 'unknown') : all;
}

/** What an instance is told apart by: P, or the number its name ends with. */
export const shortName = (i: Instance, at: number): string => (i.role === 'primary' ? 'P' : (/-(\d+)$/.exec(i.name)?.[1] ?? String(at + 1)));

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

/** How many backups of one day are a plate each. Over it, one for each level, as tall as its share. */
const PLATES_A_DAY = 4;

/** A day of many backups, the gravest at the top. However few, a level keeps enough height to be seen. */
function Levels({ backups }: { backups: readonly BackupMark[] }): ReactNode {
  const levels = backups.map((b) => phaseLevel(b.phase));
  return [...new Set(levels)]
    .sort((a, b) => rank(a) - rank(b))
    .map((level) => {
      const n = levels.filter((l) => l === level).length;
      const known = level !== 'unknown';
      return <span key={level} className={`w-full shrink-0 basis-0.75 rounded-xs ${known ? '' : 'border border-dashed border-muted'}`} style={{ flexGrow: n, ...(known ? { background: ink(level) } : {}) }} data-share={n} data-level={level} />;
    });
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
      <ol className="flex h-9 items-end gap-0.5 sm:gap-1" aria-label={`${String(drawn)} backups in the last ${String(days)} days${older > 0 ? `, ${String(older)} older` : ''}${read ? '' : ', not all read'}`}>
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
                <span className="h-4 w-full rounded-xs border border-dashed border-line" />
              ) : (
                <span className="flex h-4 w-full flex-col gap-px">
                  {list.length > PLATES_A_DAY ? <Levels backups={list} /> : list.map((b) => <Plate key={b.name} b={b} />)}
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
