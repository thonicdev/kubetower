import type { ReactNode } from 'react';

import { focusRing } from '../focus';

export interface ViewChoiceItem<T extends string> {
  key: T;
  label: string;
  /** It cannot be made now: struck out, and not to be pressed. */
  disabled?: boolean;
}

/**
 * A choice between two or three views, where exactly one is on.
 *
 * The one that is on has a background and full words, the others are muted, and
 * one that cannot be made is struck out: dimmed as well, it could not be read.
 *
 * For a set where several can be on or none, or a long list, use another
 * control.
 *
 * A finger's 44 px are past the drawing, 10 px above and below each button and
 * half the gap beside it: the drawing stays small, and no two areas meet.
 */
export function ViewChoice<T extends string>({
  label,
  items,
  value,
  onPick,
}: {
  /** What is chosen, to a screen reader. */
  label: string;
  items: readonly ViewChoiceItem<T>[];
  value: T;
  onPick: (key: T) => void;
}): ReactNode {
  return (
    <span role="group" aria-label={label} className="flex shrink-0 gap-1 rounded-lg border border-line p-0.5 max-sm:gap-0.5" data-view-choice="">
      {items.map((one) => (
        <button
          key={one.key}
          type="button"
          data-choice={one.key}
          aria-pressed={value === one.key}
          disabled={one.disabled}
          onClick={() => onPick(one.key)}
          className={`relative rounded-md px-2.5 py-1 text-xs whitespace-nowrap text-muted tabular-nums enabled:hover:text-fg aria-pressed:bg-panel-2 aria-pressed:text-fg disabled:cursor-not-allowed disabled:line-through max-sm:px-1.5 max-sm:text-2xs pointer-coarse:min-w-10.5 pointer-coarse:after:absolute pointer-coarse:after:-inset-x-px pointer-coarse:after:-inset-y-2.5 ${focusRing}`}
        >
          {one.label}
        </button>
      ))}
    </span>
  );
}
