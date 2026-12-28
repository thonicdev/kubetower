import type { ReactNode } from 'react';
import { ink, type Level } from '@kubetower/ui';

import { tileToneOf, HEALTH_TONE } from './words';

/** What the cluster holds beside what Git says: the same, apart, or not told. */
export type Joined = 'same' | 'apart' | 'unknown';

/** Argo CD's sync word as a line. A word this page does not know tells nothing. */
export const joinedOf = (sync: string): Joined => (sync === 'Synced' ? 'same' : sync === 'OutOfSync' ? 'apart' : 'unknown');

/** Argo CD's health word as a level. Only `Healthy` is fine: a word this page does not know is not. */
export function healthLevel(health: string): Level {
  if (health === 'Progressing') return 'busy';
  if (health === 'Unknown') return 'unknown';
  const tone = tileToneOf(health, HEALTH_TONE);
  return tone === 'ok' || tone === 'warn' || tone === 'bad' ? tone : 'unknown';
}

/** The line's level, and the word's. */
export const LINE: Readonly<Record<Joined, Level>> = { same: 'ok', apart: 'warn', unknown: 'unknown' };

/**
 * One Application: Git, the cluster, and the line between them. The line is
 * whole while both hold the same, cut while they do not, and dashes while
 * nobody can tell. The cube has the color of the health, or is hollow.
 */
export function GitToCluster({ joined, health }: { joined: Joined; health: Level }): ReactNode {
  const line = ink(LINE[joined]);
  const cube = ink(health);
  const hollow = health === 'unknown' || health === 'off';
  return (
    <svg aria-hidden="true" viewBox="0 0 40 28" width={40} height={28} className="shrink-0" data-joined={joined} data-cube={health}>
      <path d="M5 9 V19 M5 17 C5 13 11.5 14.5 11.5 10.5" fill="none" stroke="var(--color-deck)" strokeWidth={1.8} />
      <g fill="var(--color-deck)">
        <circle cx={5} cy={7} r={2.6} />
        <circle cx={5} cy={21} r={2.6} />
        <circle cx={11.5} cy={8.5} r={2.6} />
      </g>
      <path
        d={joined === 'apart' ? 'M15 14 H18 M23 14 H26 M18.8 10.5 L22.2 17.5' : 'M15 14 H26'}
        fill="none"
        stroke={line}
        strokeWidth={2}
        strokeLinecap="round"
        strokeDasharray={joined === 'unknown' ? '1.5 3' : undefined}
      />
      <path d="M33 6 L39 9.5 V18.5 L33 22 L27 18.5 V9.5 Z" fill={hollow ? 'none' : cube} stroke={cube} strokeWidth={1.2} strokeDasharray={hollow ? '2.5 2' : undefined} />
      {hollow ? null : <path d="M27.6 9.8 L33 13 L38.4 9.8 M33 13 V21.4" fill="none" stroke="var(--color-panel)" strokeWidth={1.1} opacity={0.75} />}
    </svg>
  );
}
