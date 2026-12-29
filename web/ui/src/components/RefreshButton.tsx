import type { ReactNode } from 'react';

import { btnSecondary } from './buttons';
import { smallTouch } from './smallTouch';

export interface RefreshButtonProps {
  /** A read is under way: the arrow turns and the button waits. */
  reading: boolean;
  onRefresh: () => void;
  /** Nothing can be read yet, such as a cluster whose user is not picked. */
  disabled?: boolean;
  title?: string;
  /** Where the button stands in its page. Its look is not the page's to change. */
  className?: string;
}

/**
 * The button that reads a page again, on every page that has one.
 *
 * The word stays while it reads, so the button keeps its width and what stands
 * beside it does not move. The arrow is drawn here rather than taken from the
 * sprite, whose `refresh` is the mark of a restart and of a reset.
 *
 * A measure taken on demand, a test of one address and a retry after a failure
 * are other acts, and keep their own words.
 */
export function RefreshButton({ reading, onRefresh, disabled = false, title, className = '' }: RefreshButtonProps): ReactNode {
  return (
    <button
      type="button"
      data-refresh=""
      onClick={onRefresh}
      disabled={disabled || reading}
      aria-busy={reading}
      title={title}
      className={`${btnSecondary} ${smallTouch} shrink-0 whitespace-nowrap ${className}`}
    >
      <svg
        aria-hidden="true"
        viewBox="0 0 16 16"
        className={`h-3.5 w-3.5 shrink-0 ${reading ? 'animate-spin motion-reduce:animate-none' : ''}`}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
      >
        <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
      Refresh
    </button>
  );
}
