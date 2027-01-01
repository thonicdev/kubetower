import { destructive } from '../destructive';
import { focusRingTight } from '../focus';

/**
 * One look per kind of button, as utility strings, with no stylesheet.
 *
 * Every button that holds a word takes `btn` plus one variant, or `btnToggle`
 * for one of a set that stays pressed. A toolbar's
 * controls keep `toolbar.ts`, and a close × is `CloseButton`.
 *
 * - **Height.** 24px at least, the smallest target WCAG 2.5.8 accepts, and
 *   44px under a coarse pointer (a phone or a tablet), where a finger is the
 *   pointer.
 * - **Disabled.** A dashed frame, no fill and a not-allowed cursor, never
 *   dimmed: its word is read like any other (`disabledFrame`, `disabledLook`).
 *   The site gives the reason, in a `title` or in text beside it: a control
 *   that refuses with no reason leaves the person guessing.
 * - **Radius.** `rounded-md`. A bare `rounded` draws no corner in this theme.
 */
export const btn =
  'inline-flex min-h-6 items-center justify-center gap-1 rounded-md border px-2 py-0.5 text-xs leading-none ' +
  'pointer-coarse:min-h-11 pointer-coarse:min-w-11 ' +
  focusRingTight;

/** The frame of a control that cannot be pressed now, by `disabled` or by
 *  `aria-disabled`. Its words keep their color. */
export const disabledFrame =
  'disabled:cursor-not-allowed disabled:border-dashed disabled:border-muted/60 disabled:bg-transparent ' +
  'aria-disabled:cursor-not-allowed aria-disabled:border-dashed aria-disabled:border-muted/60 aria-disabled:bg-transparent';

/** The same, with muted words: every control but a destructive one. */
export const disabledLook = `${disabledFrame} disabled:text-muted aria-disabled:text-muted`;

/** The usual button: Cancel, Close, Refresh, Hide, Copy. */
export const btnSecondary = `${btn} ${disabledLook} border-line text-muted hover:text-fg`;

/** The one action a dialog or a form exists for: Apply, Save, Sign in.
 *
 *  **Filled**, and that is what tells it from a pressed toggle (`btnToggle`):
 *  an accent border with no fill already means "this is the one you are on"
 *  across the console - the CPU tab, the active container, the current span -
 *  so a primary drawn the same way read as a choice already made rather than
 *  as the act the dialog is for. Last in a dialog's foot, after the way
 *  back (`DialogFoot`). */
export const btnPrimary = `${btn} ${disabledLook} border-accent bg-accent text-fg hover:bg-accent/80`;

/** One button of a set where one, or several, are pressed: a measurement, a
 *  span, a container, a scheme. Pressed is the accent border with no fill, the
 *  console's mark for "the one you are on"; the fill is the primary's. The
 *  caller still says `aria-pressed`. */
export function btnToggle(on: boolean): string {
  return on ? `${btn} ${disabledLook} border-accent text-fg` : `${btn} ${disabledLook} border-line text-muted hover:text-fg`;
}

/** An act that cannot be taken back: Delete, End every session. */
export const btnDanger = `${btn} ${disabledFrame} ${destructive}`;

/** A button set in text or in a row, with no box until it is hovered. */
export const btnGhost = `${btn} ${disabledLook} border-transparent text-muted hover:border-line hover:text-fg`;
