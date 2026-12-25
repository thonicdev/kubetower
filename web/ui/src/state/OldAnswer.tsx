import type { UseQueryResult } from '@tanstack/react-query';
import type { ReactNode } from 'react';

import { Pill } from '../components/Pill';
import { formatClock, formatInstant } from '../components/instant';

/**
 * A read that failed under an answer the page already holds. The answer stays,
 * and this goes above it: when it was read, with the day where that is not
 * today, and what the failure said, its detail in the tooltip. Nothing while there is no answer to mark, which is the
 * page's own failure to draw, and nothing once a read succeeds.
 */
export function OldAnswer({ query }: { query: Pick<UseQueryResult<unknown>, 'isError' | 'data' | 'error' | 'dataUpdatedAt'> }): ReactNode {
  if (!query.isError || query.data === undefined) return null;
  const { error } = query;
  const read = new Date(query.dataUpdatedAt);
  const today = read.toDateString() === new Date().toDateString();
  const detail = (error as { detail?: unknown } | null)?.detail;
  return (
    <p className="flex flex-wrap items-center gap-2 text-xs text-warn" role="status" data-stale="" title={typeof detail === 'string' ? detail : undefined}>
      <Pill tone="warn">Old: read at {today ? formatClock(read) : formatInstant(read)}</Pill>
      <span className="min-w-0 break-words">Refresh failed: {error instanceof Error ? error.message : String(error)}</span>
    </p>
  );
}
