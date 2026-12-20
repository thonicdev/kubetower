import type { ReactNode } from 'react';

import { focusRing } from '../focus';
import { toolbarBase } from './toolbar';

/**
 * What is done **to** the table rather than read from it: the row height.
 *
 * The row reads left to right as the two questions an operator asks of a
 * table. **Which rows** — the namespace and the filter, together at the near
 * end. **Which columns** — the Columns menu, whose foot puts an arranged
 * table's columns back. Then what is done to the table: this toggle.
 *
 * ## Compact rows is a toggle in the row
 *
 * The toggle is a preference and there is nothing to undo, and **a preference
 * that hides in a menu is one nobody finds**: it is a square beside Columns,
 * its state drawn (`aria-pressed`, accented when on).
 *
 * Row height is one setting for the whole console and not one per kind
 * (`internal/columns`): somebody who wants more rows at once wants them
 * everywhere.
 */
export interface TableMenuProps {
  /** Whether rows are currently drawn compact. `aria-pressed` is this, so a
   *  reader announces the state rather than only the label. */
  compact: boolean;
  /** Given the density to write. The whole console's, not this kind's. */
  onDensity: (compact: boolean) => void;
}

export function TableMenu({ compact, onDensity }: TableMenuProps): ReactNode {
  return (
    <button
      type="button"
      aria-pressed={compact}
      aria-label="Compact rows"
      title={compact ? 'Compact rows: on' : 'Compact rows'}
      data-control="density"
      onClick={() => {
        onDensity(!compact);
      }}
      className={`${toolbarBase} w-8 pointer-coarse:hidden ${compact ? 'border-accent bg-accent/10 text-accent' : 'border-line text-muted'} ${focusRing}`}
    >
      {/* U+2630, the trigram for heaven: three bars, rows. */}
      <span aria-hidden="true">☰</span>
    </button>
  );
}
