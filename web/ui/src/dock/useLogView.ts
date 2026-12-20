import { useState } from 'react';

/** The three view options of a log pane: all off to begin with, but wrap on
 *  a phone, where a line that does not wrap is read by scrolling sideways. */
interface LogView {
  readonly timestamps: boolean;
  readonly wrap: boolean;
  readonly json: boolean;
}

/**
 * The view options of a log pane - timestamps, wrap, JSON - held as one value
 * with one toggle each, so they are one state and not three.
 */
export function useLogView(): LogView & {
  readonly toggleTimestamps: () => void;
  readonly toggleWrap: () => void;
  readonly toggleJSON: () => void;
} {
  const [view, setView] = useState<LogView>(() => ({ timestamps: false, wrap: narrowWindow(), json: false }));
  return {
    ...view,
    toggleTimestamps: () => setView((was) => ({ ...was, timestamps: !was.timestamps })),
    toggleWrap: () => setView((was) => ({ ...was, wrap: !was.wrap })),
    toggleJSON: () => setView((was) => ({ ...was, json: !was.json })),
  };
}

/** A window narrower than a phone's 640px; never in a test's jsdom. */
export function narrowWindow(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia('(max-width: 639.98px)').matches;
}
