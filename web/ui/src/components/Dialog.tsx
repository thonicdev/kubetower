import { createContext, useContext, useEffect, useId, useRef, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';

import { KeyLayer } from '../keyboard/layers';
import { lastControl, oweFocusTo, spendKeysDown } from '../keyboard/lastPress';
import { useEscape } from '../keyboard/useKeyLayer';
import { CloseButton } from './CloseButton';
import { focusableIn } from './focusableIn';
import { keepTabInside, tabStops, topBox, useTabStaysInside } from './keepTabInside';

/**
 * A modal dialog, and the three gestures no attribute can express.
 *
 * Without these a dialog still opens, still closes, and still passes every
 * test; it just cannot be used without a mouse and does not give the keyboard
 * back.
 *
 * ## The three, and the fourth that is deliberately absent
 *
 * **Escape**, claimed at a layer from the one keyboard stack. Not a `window`
 * listener: five of those, ordered by capture phase and a `z-index` two scripts
 * read by hand, are what the stack replaced (`keyboard/layers.ts`). A dialog
 * raised from inside another dialog passes `layer` and gets the key first,
 * which is the arrangement that stopped a keystroke dismissing the *covered*
 * dialog and leaving the visible one on screen.
 *
 * **A click on the veil**, and not on the box - *"a modal that closes when you
 * miss a button by four pixels is a modal people stop reading."* The press and
 * the release must both be on the veil: a drag that began inside the box
 * reports the common ancestor as its target, and the veil *is* the ancestor,
 * so without the mousedown guard,
 * selecting text in the dialog and releasing beyond its edge would close it.
 *
 * **Focus in, and back out.** Into the thing that has to be typed if there is
 * one - `data-dialog-focus` names it - otherwise the first field, otherwise the
 * dialog. And back to whatever had the keyboard when it opened, *"so dismissing
 * a confirmation returns the operator to the icon they clicked rather than to
 * the top of the document"* - although a verb's button lost the keyboard while its
 * preview was read. Where that control is gone - a row deleted by the dialog's
 * own act, a selection bar that closed with its selection - the keyboard goes
 * into the dialog or the drawer still open, else to the row now at that place
 * in the list, else to the list's first row, rather than to `<body>`
 * (`giveBack`). The Enter or Space that closed the dialog does nothing more:
 * what takes the focus next hears neither its repeats nor its release.
 *
 * **Tab stays inside** (`keepTabInside`), as `aria-modal` tells assistive
 * technology it does: the page behind the veil takes no click, so a Tab that
 * reached it walked into controls nobody can see. It is not the trap that
 * survives a failed request: Escape and the veil always close the dialog,
 * whatever the request behind it did - failed, hung or never answered - and
 * the rail's nameplate editor (`shell/ClusterEditor.tsx`) holds Tab the same
 * way.
 *
 * ## Where it is drawn
 *
 * **On the document's body**, whoever opens it. A `z-index` only counts
 * inside the nearest ancestor that makes a stacking context of its own: a
 * dialog opened in the drawer's sheet (`z-20` below 640px) or in the selection
 * bar (`z-10`) was held at that level, whatever its own `z-40` says, and the
 * menu's flyout (`z-30`) or the dock's scope menu was drawn over its buttons.
 * React still bubbles its events to the component that opened it.
 *
 * A dialog opened from inside another dialog stays inside it: the outer one
 * is already on the body, and two dialogs mounted in one commit would
 * otherwise be appended inner first, under the outer one.
 *
 * ## What it is not
 *
 * `<dialog showModal>` is not used. It brings a focus trap and the browser's own
 * top-layer Escape handling, which is a sixth undeclared claimant of the key -
 * exactly what the keyboard stack exists to prevent, arriving from the platform
 * instead of from a script.
 */
export interface DialogProps {
  /** What it is called. Rendered as the heading and wired to `aria-labelledby`,
   *  because a dialog with no accessible name is announced as "dialog". */
  title: string;
  onClose: () => void;
  children: ReactNode;
  /** Where it sits in the keyboard stack. **Name the layer this thing *is*,
   *  not the one it currently gets away with**: `KeyLayer.Confirm` for a
   *  confirmation, `KeyLayer.Overlay` for something drawn over a dialog - a
   *  full-size chart, a lightbox.
   *
   *  Not "only when raised from inside another dialog": a confirmation not
   *  raised from inside a dialog *yet* is held up on a shared layer only by
   *  the tie-break - "whatever opened last" - and that stops holding on the
   *  refactor that opens it from somewhere else.
   *
   *  Omitting it is the `Dialog` layer and is allowed, for a dialog. The
   *  omission is not silent: `keyboard/dialogLayers.test.ts` lists every call
   *  site that takes the default, so a new one fails until somebody writes down
   *  why it is the right one. */
  layer?: KeyLayer | number;
  /** The label on the close control. */
  closeLabel?: string;
  /** Whether the header draws its close control. Escape and a click on the veil
   *  still close it: a dialog that has its own way back (the apply
   *  confirmation's *Back*) says it once rather than twice. Default true. */
  showClose?: boolean;
  /** Whether the dialog takes Escape. False while something drawn inside it
   *  holds a lower layer that has to be asked first - the enlarged manifest's
   *  find bar (`KeyLayer.Find`) is under `Dialog` in the stack, so the dialog
   *  has to step aside for one Escape. Default true. */
  takesEscape?: boolean;
  /** How much room it takes. `default` is a confirmation's width; `viewport`
   *  is most of the window, for a document rather than a question - the metrics
   *  panel's full-size chart, and the manifest editor, which is 80 to 120
   *  columns of YAML and was unreadable at the drawer's width. The two widths
   *  are here rather than passed as a class so a third size is a decision and
   *  not a string - and `wide` is that decision, taken once: the rail's
   *  Arrange, one step above `default`.
   *
   *  It is a **width**. How tall a viewport dialog is comes from its own
   *  content - `Metrics.tsx` asks for `h-[60vh]`, `ManifestEditor.tsx` for
   *  `h-[75vh]` - because the two have different reasons for their height and
   *  neither reason belongs to the dialog. */
  size?: 'default' | 'wide' | 'viewport' | 'sheet';
  /** Where it is held. `top` keeps its top edge still while its height changes:
   *  for a dialog whose own buttons change what it shows. Centred, such a
   *  button moves from under the finger, and the next press can land on the
   *  veil. Default `center`. */
  place?: 'center' | 'top';
  /** `danger` frames the box in red - a tinted border - so an act that removes
   *  something is recognized while the pointer is still moving, before the
   *  button is read. No bar down the left edge, on every danger dialog alike.
   *  */
  tone?: 'default' | 'danger';
}

export function Dialog({
  title,
  onClose,
  children,
  layer = KeyLayer.Dialog,
  closeLabel = 'Close',
  showClose = true,
  takesEscape = true,
  size = 'default',
  place = 'center',
  tone = 'default',
}: DialogProps): ReactNode {
  const titleId = useId();
  const box = useRef<HTMLDivElement>(null);
  // Whether the press that may become a click started on the veil. Never
  // rendered, so a ref and not state.
  const pressedVeil = useRef(false);

  useEscape(layer, onClose, takesEscape);

  useFocusHandover(box);
  useTabStaysInside(box);

  const nested = useContext(InsideDialog);
  const veil = (
    <InsideDialog.Provider value={true}>
      <div
        // The veil. `z-40` keeps it over the page and under nothing in particular:
        // which dialog owns Escape is the `layer` above, so this number is only
        // about paint.
        className={`fixed inset-0 z-40 flex justify-center bg-bg/80 p-4 ${place === 'top' ? 'items-start sm:pt-[8vh]' : 'items-center'} ${VEIL[size]}`}
        onMouseDown={(event) => {
          pressedVeil.current = event.target === event.currentTarget;
        }}
        onClick={(event) => {
          if (event.target !== event.currentTarget) return;
          if (!pressedVeil.current) return;
          onClose();
        }}
      >
        <div
          ref={box}
          role="dialog"
          aria-modal="true"
          aria-labelledby={titleId}
          onKeyDown={keepTabInside}
          data-tone={tone}
          className={`flex max-h-full w-full flex-col overflow-hidden rounded-xl border bg-panel text-sm ${SIZE[size]} ${TONE[tone]}`}
        >
          <div className="flex shrink-0 items-center justify-between gap-2 px-4 pt-4">
            <h2 id={titleId} className="min-w-0 text-lg font-medium wrap-anywhere">
              {title}
            </h2>
            {showClose && <CloseButton size="dialog" onClick={onClose} label={closeLabel} escape={takesEscape} />}
          </div>

          <div
            data-dialog-body=""
            className={`min-h-0 flex-1 overflow-auto px-4 pt-3 pb-4 ${place === 'top' ? '[scrollbar-gutter:stable]' : ''}`}
          >
            {children}
          </div>
        </div>
      </div>
    </InsideDialog.Provider>
  );
  return nested ? veil : createPortal(veil, document.body);
}

/** Whether a dialog is being drawn inside another one (`Dialog`, *Where it is
 *  drawn*). */
const InsideDialog = createContext(false);

/** A dialog's row of buttons where it sits inside the body - in the form it
 *  submits, say: it stays at the bottom of the body's scroll, over what scrolls
 *  under it, so the buttons are in view on a window too short for the whole
 *  dialog. The row is the last thing in its scroll. */
export const dialogFoot =
  'sticky -bottom-4 z-10 -mb-4 bg-panel pt-3 pb-4 shadow-[-1rem_0_0_var(--color-panel),1rem_0_0_var(--color-panel)]'; // style-allow: the body's 1rem side padding, painted beside the row so nothing shows through, without widening what scrolls

/** Full class strings, looked up - never built by interpolation, because
 *  Tailwind finds utilities by scanning source text. */
const SIZE: Readonly<Record<NonNullable<DialogProps['size']>, string>> = {
  default: 'max-w-2xl',
  // Arrange the rail: a row per cluster carrying the tile, two fields, the
  // sixteen swatches and five controls. One step up the scale from default.
  wide: 'max-w-3xl',
  // Roughly four fifths of the window across: enough that a week of samples is
  // readable and that a manifest's longest line fits without wrapping, with a
  // margin left that still reads as a veil to click on.
  // Under 640px it is the whole screen: a window with a margin on a phone is
  // a margin and nothing to read in.
  viewport: 'max-w-[80vw] max-sm:h-full max-sm:max-w-none max-sm:rounded-none max-sm:border-0',
  // A settings form: a box under 640px of window, and the whole screen below it.
  sheet: 'max-w-lg max-sm:h-full max-sm:max-w-none max-sm:rounded-none max-sm:border-0',
};

/** The veil's padding, taken away where the box is the whole screen. */
const VEIL: Readonly<Record<NonNullable<DialogProps['size']>, string>> = {
  default: '',
  wide: '',
  viewport: 'max-sm:p-0',
  sheet: 'max-sm:p-0',
};

const TONE: Readonly<Record<NonNullable<DialogProps['tone']>, string>> = {
  default: 'border-line',
  danger: 'border-bad/45',
};

/**
 * Take the keyboard on open and give it back on close.
 *
 * The opener is read in the effect rather than during render: a render may be
 * discarded, and `document.activeElement` read from a discarded one is a
 * question asked at a moment that never happened.
 *
 * The focus order is: the typed confirmation, then a number field, then the
 * commit button, then the way out - "the thing the operator came here to do,
 * and the way out if there is nothing to do". `data-dialog-focus` is the first
 * of those made explicit rather than inferred from a name the server happened
 * to choose.
 */
function useFocusHandover(box: RefObject<HTMLDivElement | null>): void {
  useEffect(() => {
    const mine = box.current;
    const opener = openerNow();
    const place = rowPlaceOf(opener);
    // `preventScroll`, because focusing the first field of a tall dialog
    // otherwise scrolls its own heading off the top of itself.
    if (mine !== null) firstControl(mine)?.focus({ preventScroll: true });

    return () => {
      // The key that closed this one may still be down.
      spendKeysDown();
      const here = document.activeElement;
      // Something else has taken the keyboard already.
      if (here !== null && here !== document.body && mine?.contains(here) !== true) return;
      giveBack(mine, opener, place);
    };
  }, [box]);
}

function firstControl(root: HTMLElement): HTMLElement | null {
  return (
    root.querySelector<HTMLElement>('[data-dialog-focus]') ??
    root.querySelector<HTMLElement>(
      'input:not([type="hidden"]):not([disabled]), textarea:not([disabled]), select:not([disabled])',
    ) ??
    root.querySelector<HTMLElement>('button[type="submit"]:not([disabled])') ??
    root.querySelector<HTMLElement>('button:not([disabled])')
  );
}

/** The control standing in for an opener that could not take the focus back
 *  yet: a dialog opened next is still that opener's (`giveBack`). */
let standIn: Element | null = null;

/**
 * The control a dialog opening now was opened from: the one that has the
 * keyboard, or the last one the person acted on where nothing has it - a
 * verb's button goes disabled while its preview is read, and the browser then
 * drops the focus to `<body>`.
 */
function openerNow(): HTMLElement | null {
  const here = document.activeElement;
  if (here instanceof HTMLElement && here !== document.body && here !== standIn) return here;
  return lastControl();
}

/** The list row an opener sat in: its body and its index there. */
interface RowPlace {
  body: Element;
  index: number;
}

function rowPlaceOf(opener: Element | null): RowPlace | undefined {
  const row = opener?.closest('tbody > tr');
  const body = row?.parentElement;
  if (row === null || row === undefined || body === null || body === undefined) return undefined;
  return { body, index: Array.prototype.indexOf.call(body.children, row) };
}

/** Focus it, and say whether it took: a control still in the document can be
 *  disabled or in a hidden panel, where focusing it silently does nothing. */
function takes(target: HTMLElement | null | undefined): boolean {
  target?.focus({ preventScroll: true });
  return target !== null && target !== undefined && document.activeElement === target;
}

/**
 * Where the keyboard goes when a dialog closes: the control that opened it.
 * Where that one is gone, or cannot take it, into what is still open on top -
 * another dialog, else the drawer - and never behind it. With nothing open, the
 * row now at the opener's place in its list, or the list's last where it got
 * shorter, else the first row of the list on the page.
 *
 * A dialog that opened by itself is closed the same way: back to the control
 * that had the keyboard, or to the last one acted on where that one had lost it
 * by going disabled. Where that control is gone or still disabled, into what is
 * still open, else to the list as above. The keyboard stays on `<body>` only
 * where there was no such control as the dialog opened, and nothing is open.
 *
 * One confirmation can follow another in one commit, the outcome after the
 * plan, while the verb's button is still disabled: the button is still owed the
 * focus when the second one closes.
 */
function giveBack(closing: HTMLElement | null, opener: HTMLElement | null, place: RowPlace | undefined): void {
  const over = topBox(closing);
  if (opener !== null && opener.isConnected && over?.contains(opener) !== false && takes(opener)) return;

  const layer = over ?? document.querySelector<HTMLElement>('#drawer:not([hidden])');
  if (layer !== null) {
    if (!takes(firstControl(layer))) takes(tabStops(layer)[0]);
  } else if (opener !== null) {
    const rows = place !== undefined && place.body.isConnected ? place.body.children : undefined;
    const row = rows?.[Math.min(place?.index ?? 0, rows.length - 1)];
    // `data-rowid`: a long list scrolled down starts with a spacer row.
    const first = document.querySelector('#page tbody > tr[data-rowid]');
    if (row === undefined || !takes(focusableIn(row))) takes(first === null ? null : focusableIn(first));
  }

  if (opener !== null && opener.isConnected) {
    standIn = document.activeElement;
    oweFocusTo(opener);
  }
}
