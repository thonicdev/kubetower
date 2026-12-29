import type { ReactNode } from 'react';

import { focusRing } from '../focus';

export interface ViewChoiceItem<T extends string> {
  key: T;
  label: string;
  /** It cannot be made now: dimmed, and not to be pressed. */
  disabled?: boolean;
}

/**
 * A choice between two or three views, where exactly one is on.
 *
 * For a set where several can be on or none, or a long list, use another
 * control.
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
    <span role="group" aria-label={label} className="flex shrink-0 gap-1 rounded-lg border border-line p-0.5" data-view-choice="">
      {items.map((one) => (
        <button
          key={one.key}
          type="button"
          data-choice={one.key}
          aria-pressed={value === one.key}
          disabled={one.disabled}
          onClick={() => onPick(one.key)}
          className={`rounded-md px-2.5 py-1 text-xs whitespace-nowrap tabular-nums aria-pressed:bg-panel-2 disabled:cursor-not-allowed disabled:opacity-50 pointer-coarse:min-h-11 pointer-coarse:min-w-11 ${focusRing}`}
        >
          {one.label}
        </button>
      ))}
    </span>
  );
}
