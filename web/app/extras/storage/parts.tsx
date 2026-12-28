import type { ReactNode } from 'react';
import { Failure, Mark, NoMetrics, Pill, btnSecondary, ink, rank, type Level } from '@kubetower/ui';

import { ORPHAN_HINTS, ORPHAN_WORDS, StorageProblem, VIA_WORDS, bytes, type Claim, type Fill, type FillSource, type Orphan, type Section, type SnapshotSection } from './data';

/** A level's fill, written out whole so Tailwind finds each class. */
export const LEVEL_FILL = { ok: 'bg-ok', warn: 'bg-warn', bad: 'bg-bad' } as const;
export const LEVEL_TEXT = { ok: 'text-ok', warn: 'text-warn', bad: 'text-bad' } as const;

/**
 * One claim's fill: a bar graded at 80 and 90 %, with used of capacity beside
 * it. A claim with no figure draws its state, never an empty bar - an empty
 * bar reads as 0 %.
 */
export function FillBar({ fill, wide = false }: { fill: Fill; wide?: boolean }): ReactNode {
  switch (fill.state) {
    case 'unmounted':
      return (
        <span data-fill="unmounted" className="text-xs text-muted" title="No running pod mounts it">
          —
        </span>
      );
    case 'unread':
      // Mounted, and neither the metrics backend nor its kubelet gave a
      // figure: the console's quiet No metrics available (#91), never a 0.
      return (
        <span data-fill="unread">
          <NoMetrics variant="badge" detail="Neither the metrics backend nor the kubelet gave a figure for this claim" />
        </span>
      );
    case 'shared':
      return (
        <span data-fill="shared" className="flex items-center gap-1.5 text-xs" title="Shared filesystem: the capacity is the whole share">
          <Pill>shared</Pill>
          <span className="tabular-nums">{bytes(fill.usedBytes ?? 0)}</span>
        </span>
      );
  }
  const percent = Math.max(0, Math.min(100, fill.percent ?? 0));
  const level = fill.level ?? 'ok';
  const reading = `${bytes(fill.usedBytes ?? 0)} of ${bytes(fill.capacityBytes ?? 0)}`;
  return (
    <span data-fill="measured" data-level={level} className={`flex min-w-0 items-center gap-2 ${wide ? 'w-full' : ''}`} title={reading}>
      <span
        role="meter"
        aria-label="Used"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(percent)}
        className={`relative h-2 overflow-hidden rounded-full bg-panel-2 ${wide ? 'min-w-12 max-w-64 flex-1' : 'w-20 shrink-0'}`}
      >
        <span className={`absolute inset-y-0 left-0 rounded-full ${LEVEL_FILL[level]}`} style={{ width: `${String(percent)}%` }} />
        <span className="absolute inset-y-0 w-px bg-bg" style={{ left: '80%' }} />
        <span className="absolute inset-y-0 w-px bg-bg" style={{ left: '90%' }} />
      </span>
      <span className={`text-xs tabular-nums ${LEVEL_TEXT[level]}`}>{`${String(Math.round(percent))}%`}</span>
    </span>
  );
}

export function OrphanPill({ orphan }: { orphan: Orphan | undefined }): ReactNode {
  if (orphan === undefined) return null;
  return (
    <span data-orphan={orphan}>
      <Pill tone="warn" title={ORPHAN_HINTS[orphan]}>
        {ORPHAN_WORDS[orphan]}
      </Pill>
    </span>
  );
}

/** One thing wrong with an object: its word, and why on hover. */
export interface Trouble {
  key: string;
  level: Level;
  word: string;
  hint?: string | undefined;
}

const PHASE_LEVEL: Readonly<Record<string, Level>> = { Bound: 'ok', Pending: 'warn', Lost: 'bad', Released: 'warn', Available: 'warn', Failed: 'bad' };

/** A phase this page does not know is not taken for a good one. */
export const phaseLevel = (phase: string): Level => PHASE_LEVEL[phase] ?? 'unknown';

/** What a phase and an orphan say; of one that is bound and in use, nothing. */
export function stateOf(phase: string | undefined, orphan: Orphan | undefined): Trouble[] {
  return [
    ...(phase === undefined || phaseLevel(phase) === 'ok' ? [] : [{ key: 'phase', level: phaseLevel(phase), word: phase }]),
    ...(orphan === undefined ? [] : [{ key: orphan, level: 'warn' as const, word: ORPHAN_WORDS[orphan], hint: ORPHAN_HINTS[orphan] }]),
  ];
}

/** What is wrong with a claim, its disk first. */
export function troublesOf(c: Claim): Trouble[] {
  return [
    ...(c.fill.level === 'bad' ? [{ key: 'fill', level: 'bad' as const, word: 'Almost full' }] : c.fill.level === 'warn' ? [{ key: 'fill', level: 'warn' as const, word: 'Filling up' }] : []),
    ...stateOf(c.phase, c.orphan),
    ...(c.snapshot?.ready === false ? [{ key: 'snapshot', level: 'warn' as const, word: 'Snapshot not ready', hint: c.snapshot.name }] : []),
    ...(c.fill.state === 'unread' ? [{ key: 'unread', level: 'unknown' as const, word: 'No metrics', hint: 'Neither the metrics backend nor the kubelet gave a figure for this claim' }] : []),
    ...(c.mount === 'unknown' ? [{ key: 'mount', level: 'unknown' as const, word: 'Mount not read', hint: 'The pods could not all be read' }] : []),
  ];
}

/** The words of what is wrong, after one mark: the gravest one's. */
export function Troubles({ of, small = false }: { of: readonly Trouble[]; small?: boolean }): ReactNode {
  const worst = [...of].sort((a, b) => rank(a.level) - rank(b.level))[0];
  if (worst === undefined) return null;
  return (
    <span className={`flex items-start gap-1.5 @max-2xs:gap-1 ${small ? 'text-xs' : ''}`} data-troubles={worst.level}>
      <span className={`flex shrink-0 items-center ${small ? 'h-4' : 'h-5'}`}>
        <Mark level={worst.level} size={11} />
      </span>
      <span className="whitespace-normal">
        {of.map((t, i) => (
          <span key={t.key} data-trouble={t.key} title={t.hint}>
            {i === 0 ? '' : ' · '}
            {t.word}
          </span>
        ))}
      </span>
    </span>
  );
}

/** A claim's disk color: its fill's, unless the claim itself is not bound. */
export const diskLevel = (c: Pick<Claim, 'phase' | 'fill'>): Level => (phaseLevel(c.phase) === 'ok' ? (c.fill.level ?? 'ok') : phaseLevel(c.phase));

/** A claim as a disk filled to its share. With no share known it is dashes and holds nothing: an empty disk would read as 0 %. */
export function Disk({ share, level }: { share: number | null; level: Level }): ReactNode {
  const top = 5;
  const bottom = 23;
  const y = share === null ? bottom : bottom - (bottom - top) * Math.max(0.04, Math.min(1, share));
  const color = ink(level);
  return (
    <svg aria-hidden="true" data-disk={share === null ? 'none' : level} data-share={share === null ? undefined : share.toFixed(2)} viewBox="0 0 24 28" width={22} height={26} className="shrink-0">
      {share === null ? null : (
        <>
          <path d={`M3 ${String(y)} A9 3.2 0 0 0 21 ${String(y)} V${String(bottom)} A9 3.2 0 0 1 3 ${String(bottom)} Z`} fill={color} opacity={0.85} />
          <ellipse cx={12} cy={y} rx={9} ry={3.2} fill={color} />
        </>
      )}
      <g fill="none" stroke="var(--color-muted)" strokeWidth={1.2} strokeDasharray={share === null ? '2.5 2' : undefined}>
        <ellipse cx={12} cy={top} rx={9} ry={3.2} />
        <path d={`M3 ${String(top)} V${String(bottom)} A9 3.2 0 0 0 21 ${String(bottom)} V${String(top)}`} />
      </g>
    </svg>
  );
}

/** A claim's fill in figures, the bytes on hover; a share has no percentage. */
export function Used({ fill }: { fill: Fill }): ReactNode {
  if (fill.state === 'shared') {
    return (
      <span data-fill="shared" title="Shared filesystem: the capacity is the whole share">
        {bytes(fill.usedBytes ?? 0)}
        <span className="block text-2xs text-muted">shared</span>
      </span>
    );
  }
  if (fill.state !== 'measured') {
    return (
      <span data-fill={fill.state} className="text-muted" title={fill.state === 'unmounted' ? 'No running pod mounts it' : undefined}>
        —
      </span>
    );
  }
  const level = fill.level ?? 'ok';
  return (
    <span data-fill="measured" data-level={level} className={level === 'ok' ? undefined : 'font-semibold'} title={`${bytes(fill.usedBytes ?? 0)} of ${bytes(fill.capacityBytes ?? 0)}`}>
      {`${String(Math.round(Math.max(0, Math.min(100, fill.percent ?? 0))))}%`}
    </span>
  );
}

/** What gave the fill figures, in words: the metrics backend, the
 *  kubelets, or both (#91). Nothing when nothing gave one. */
export function FillVia({ fill }: { fill: FillSource }): ReactNode {
  const via = fill.via ?? [];
  if (via.length === 0) return null;
  const words = via.map((one) => VIA_WORDS[one] ?? one);
  return (
    <span data-fill-via={via.join(',')} title={`Fill read from ${words.join(' and ')}`}>
      {words.join(' + ')}
    </span>
  );
}

/** Where the fill figures come from, when they are not all there: one line.
 *  None at all reads as the console's quiet No metrics available, the reason
 *  and what grants it on hover. */
export function SourceLine({ fill }: { fill: FillSource }): ReactNode {
  if (fill.state === 'read' || fill.state === 'none' || fill.message === undefined) return null;
  if (fill.state === 'unreadable') {
    const detail = [fill.message, fill.detail].filter((part) => part !== undefined && part !== '').join('\n');
    return (
      <span data-source="unreadable">
        <NoMetrics detail={detail} />
      </span>
    );
  }
  return (
    <p role="status" data-source={fill.state} className="text-xs text-warn" title={fill.detail}>
      {fill.message}
    </p>
  );
}

/** A read beside the claims that did not succeed, as a badge. */
export function SectionBadge({ section }: { section: Section }): ReactNode {
  if (section.state === 'read') return null;
  const tone = section.state === 'absent' ? undefined : section.state === 'refused' ? 'warn' : 'bad';
  return (
    <span data-section={section.state}>
      <Pill tone={tone} title={section.detail}>
        {section.message ?? section.state}
      </Pill>
    </span>
  );
}

/** The snapshot kinds' state: absent, refused and failed are three badges. */
export function SnapshotBadge({ snapshots }: { snapshots: SnapshotSection }): ReactNode {
  return <SectionBadge section={snapshots} />;
}

export function ProblemNotice({ error, onRetry }: { error: unknown; onRetry?: () => void }): ReactNode {
  if (!(error instanceof StorageProblem)) return <Failure error={error} onRetry={onRetry} />;
  return (
    <div role="status" data-problem={error.problem} className="flex flex-col gap-1 rounded-lg border border-line bg-panel-2 p-3 text-sm">
      <p className={`font-medium ${error.refused ? 'text-warn' : 'text-bad'}`} title={error.detail}>
        {error.refused ? 'Refused' : 'Could not read'}
      </p>
      <p className="text-xs text-muted" title={error.detail}>
        {error.message}
      </p>
      {onRetry === undefined || error.refused ? null : (
        <button type="button" onClick={onRetry} className={`self-start ${btnSecondary}`}>
          Try again
        </button>
      )}
    </div>
  );
}
