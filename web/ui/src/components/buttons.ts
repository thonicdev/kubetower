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
 * - **Disabled.** A dashed frame, no fill, muted words and a not-allowed
 *   cursor, the same for every kind, the red one included (`disabledLook`).
 *   Never dimmed: its word is read.
 *   The site gives the reason, in a `title` or in text beside it: a control
 *   that refuses with no reason leaves the person guessing.
 * - **Radius.** `rounded-md`. A bare `rounded` draws no corner in this theme.
 */
const shape =
  'inline-flex min-h-6 items-center justify-center gap-1 rounded-md border px-2 py-0.5 text-xs leading-none ' +
  'pointer-coarse:min-h-11 pointer-coarse:min-w-11 ' +
  focusRingTight;

const disabled =
  'disabled:cursor-not-allowed disabled:border-dashed disabled:bg-transparent disabled:text-muted/90 ' +
  'aria-disabled:cursor-not-allowed aria-disabled:border-dashed aria-disabled:bg-transparent aria-disabled:text-muted/90';

/** A control that cannot be pressed now, by `disabled` or by `aria-disabled`. */
export const disabledLook = `${disabled} disabled:border-muted/35 aria-disabled:border-muted/35`;

/** The same for one of a set that is pressed: the choice made keeps its blue
 *  frame, in dashes. */
export const disabledPressed = `${disabled} disabled:border-accent aria-disabled:border-accent`;

/** Every kind of button below, and what a site that colors its own starts from. */
export const btn = `${shape} ${disabledLook}`;

/** The usual button: Cancel, Close, Refresh, Hide, Copy. */
export const btnSecondary = `${btn} border-line text-muted hover:text-fg`;

/** The one action a dialog or a form exists for: Apply, Save, Sign in.
 *
 *  **Filled**, and that is what tells it from a pressed toggle (`btnToggle`):
 *  an accent border with no fill already means "this is the one you are on"
 *  across the console - the CPU tab, the active container, the current span -
 *  so a primary drawn the same way read as a choice already made rather than
 *  as the act the dialog is for. Last in a dialog's foot, after the way
 *  back (`DialogFoot`). */
export const btnPrimary = `${btn} border-accent bg-accent text-fg hover:bg-accent/80`;

/** One button of a set where one, or several, are pressed: a measurement, a
 *  span, a container, a scheme. Pressed is the accent border with no fill, the
 *  console's mark for "the one you are on"; the fill is the primary's. Disabled,
 *  it still tells which one is chosen. The caller still says `aria-pressed`. */
export function btnToggle(on: boolean): string {
  return on ? `${shape} ${disabledPressed} border-accent text-fg` : `${btn} border-line text-muted hover:text-fg`;
}

/** An act that cannot be taken back: Delete, End every session. Red once it can
 *  be pressed, and only then. */
export const btnDanger = `${btn} ${destructive}`;

/** A button set in text or in a row, with no box until it is hovered. */
export const btnGhost = `${btn} border-transparent text-muted hover:border-line hover:text-fg`;
