import type { ReactNode, Ref } from 'react';

import { btnSecondary } from './buttons';
import { dialogFoot } from './Dialog';
import { smallTouchRow } from './smallTouch';

export interface DialogFootProps {
  /** The way back: `Cancel`, or the word that stands for it. */
  cancel: {
    label?: string;
    onClick: () => void;
    disabled?: boolean;
    /** The keyboard lands here when the dialog opens. */
    focus?: boolean;
  };
  /** The way back's button, for a dialog that moves the focus to it later. */
  cancelRef?: Ref<HTMLButtonElement>;
  /** The act, where there is one: `btnPrimary`, or `btnDanger` for one that
   *  cannot be taken back. */
  children?: ReactNode;
  /** What stands at the other end of the row: a mark, a count, a link. */
  start?: ReactNode;
  /** A foot that is not in the dialog's scroll says so: an editor's, under a
   *  text that scrolls by itself. */
  still?: boolean;
  className?: string;
}

/**
 * The end of a dialog: the way back, then the act, on the right.
 *
 * The way back is drawn here and the act is what the dialog hands over, so no
 * dialog can put them in another order: the keyboard goes through them as the
 * screen shows them. Which of the two has the focus when the dialog opens is
 * another question, and the dialog's own (`focus`, `data-dialog-focus`).
 *
 * The row wraps, for a long act on a narrow phone: each button keeps its words
 * and its height, small under a finger too.
 */
export function DialogFoot({ cancel, cancelRef, children, start, still = false, className = '' }: DialogFootProps): ReactNode {
  return (
    <div data-dialog-foot="" className={`flex flex-wrap items-center justify-end gap-2 ${smallTouchRow} ${still ? '' : dialogFoot} ${className}`}>
      {start === undefined || start === null ? null : <div className="mr-auto flex min-w-0 items-center gap-2">{start}</div>}
      <button
        ref={cancelRef}
        type="button"
        data-dialog-cancel=""
        {...(cancel.focus === true ? { 'data-dialog-focus': '' } : {})}
        onClick={cancel.onClick}
        disabled={cancel.disabled}
        className={btnSecondary}
      >
        {cancel.label ?? 'Cancel'}
      </button>
      {children}
    </div>
  );
}
