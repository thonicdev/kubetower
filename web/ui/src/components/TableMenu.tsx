import { useId, useState, type ReactNode } from 'react';

import { KeyLayer } from '../keyboard/layers';
import { useEscape } from '../keyboard/useKeyLayer';
import { focusRing } from '../focus';
import { toolbarBase, toolbarSquare } from './toolbar';
import { MenuScrim } from './MenuScrim';

/**
 * What is done **to** the table rather than read from it: row height, and
 * putting this table's columns back.
 *
 * The row reads left to right as the two questions an operator asks of a
 * table. **Which rows** — the namespace and the filter, together at the near
 * end. **Which columns** — the Columns menu. Then what is done to the table:
 * the row height toggle and, where there is something to undo, the `⋯`.
 *
 * ## Compact rows is a toggle in the row, Reset is behind the `⋯`
 *
 * The toggle is a preference and there is nothing to undo, and **a preference
 * that hides in a menu is one nobody finds**: it is a square beside Columns,
 * its state drawn (`aria-pressed`, accented when on). Reset is an undo:
 * offered only when there is something to go back from, which
 * `ListPage.columnsCustomised` is the server's answer to, so the `⋯` that
 * holds it is drawn only then.
 *
 * Row height is one setting for the whole console and not one per kind
 * (`internal/columns`): somebody who wants more rows at once wants them
 * everywhere.
 *
 * ## The dot on the `⋯`
 *
 * The `⋯` carries a dot, and an `sr-only` sentence beside it says the same
 * thing to a reader: **an operator cannot tell, from a table, that this one is
 * not the default one.** `aria-label` stays `More table options`: a control
 * whose *name* changes with its state is one a screen-reader user has to learn
 * twice.
 *
 * ## The item says what it forgets
 *
 * `Reset columns` forgets the widths, the column order **and** which columns
 * are hidden, so the menu names all three under the label, before the click
 * rather than after it.
 *
 * ## The keyboard, and why not a `document` listener
 *
 * Escape closes it, claimed at `KeyLayer.Menu` from the one keyboard stack, and
 * a click elsewhere closes it through a real element in the tree - `MenuScrim`,
 * the one copy every menu shares. Both for `ColumnMenu`'s reason: React
 * attaches its own listeners at the root, and a hand-written `document.addEventListener` runs in
 * a different phase and fires for elements React is mid-unmount.
 */
export interface TableMenuProps {
  /** Whether rows are currently drawn compact. `aria-pressed` is this, so a
   *  reader announces the state rather than only the label. */
  compact: boolean;
  /** Given the density to write. The whole console's, not this kind's. */
  onDensity: (compact: boolean) => void;
  /** Forget every preference for this kind: the widths, the column order and
   *  which columns are hidden. Three arrangements behind one verb - the store
   *  and the endpoint take a scope, this does not carry one yet, and the item
   *  below says all three out loud so the price is read before the click. */
  onReset: () => void;
  /** Whether the server says anything is stored for this kind, which is the
   *  only thing that decides whether Reset, and the `⋯` holding it, is drawn. */
  arranged: boolean;
}

export function TableMenu({ compact, onDensity, onReset, arranged }: TableMenuProps): ReactNode {
  const [open, setOpen] = useState(false);
  const panelId = useId();
  const arrangedId = useId();

  useEscape(
    KeyLayer.Menu,
    () => {
      setOpen(false);
    },
    open,
  );

  const density = (
    <button
      type="button"
      aria-pressed={compact}
      aria-label="Compact rows"
      title={compact ? 'Compact rows: on' : 'Compact rows'}
      data-control="density"
      onClick={() => {
        onDensity(!compact);
      }}
      className={`${toolbarBase} w-8 ${compact ? 'border-accent bg-accent/10 text-accent' : 'border-line text-muted'} ${focusRing}`}
    >
      {/* U+2630, the trigram for heaven: three bars, rows. */}
      <span aria-hidden="true">☰</span>
    </button>
  );
  if (!arranged) return density;

  return (
    <>
      {density}
      <div className="relative">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={panelId}
          aria-label="More table options"
          // The state is a *description* and not part of the name. A name that
          // changes with the state is a control a screen-reader user has to learn
          // twice, and it is what every test in the tree finds this button by.
          aria-describedby={arrangedId}
          title="More: put this table's columns back"
          onClick={() => {
            setOpen((was) => !was);
          }}
          className={`relative ${toolbarSquare} text-muted ${focusRing}`}
        >
          {/* U+22EF, a midline horizontal ellipsis. */}
          <span aria-hidden="true">⋯</span>

          {/* The dot is the whole of the discoverability half, and it says nothing
              to a screen reader: a colored circle is not a sentence. The sentence
              is the `sr-only` span beside it, referenced from `aria-describedby`
              above, so both readings carry the same fact once. */}
          <span
            aria-hidden="true"
            data-testid="table-arranged"
            className="absolute -right-0.5 -top-0.5 h-1.5 w-1.5 rounded-full bg-accent"
          />
          <span id={arrangedId} className="sr-only">
            this table is arranged
          </span>
        </button>

        {open ? (
          <>
            <MenuScrim
              onDismiss={() => {
                setOpen(false);
              }}
            />

            <div
              id={panelId}
              className="absolute right-0 z-20 mt-1 w-56 rounded-lg border border-line bg-panel-2 p-2 shadow-lg"
            >
              <button
                type="button"
                title="Forget this table's column widths, its column order and which columns are hidden"
                onClick={() => {
                  onReset();
                  setOpen(false);
                }}
                className={`flex w-full items-start gap-2 rounded-sm px-1 py-1 text-left text-sm ${focusRing}`}
              >
                <span aria-hidden="true" className="inline-block w-3 shrink-0">
                  {' '}
                </span>
                <span>
                  <span className="block">Reset columns</span>
                  {/* What it costs, read before the click: one word would cover
                      three acts, and cost a column order nobody had asked about.

                      Hidden from a reader because the `title` above already says
                      the same thing and says it in full. Two announcements of one
                      fact is the noise that gets a reader turned off - and it
                      would also fold this line into the control's *name*, which
                      is what a reader identifies the item by. */}
                  <span aria-hidden="true" className="block text-xs text-muted">
                    widths, order and hidden columns
                  </span>
                </span>
              </button>
            </div>
          </>
        ) : null}
      </div>
    </>
  );
}
