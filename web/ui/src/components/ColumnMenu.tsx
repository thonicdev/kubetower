import { useId, useRef, useState, type ReactNode } from 'react';

import { KeyLayer } from '../keyboard/layers';
import { useEscape } from '../keyboard/useKeyLayer';
import { focusRing } from '../focus';
import { toolbarControl } from './toolbar';
import { arrangeAll, isLastVisible, type Arrangeable } from './columns';
import { CloseButton } from './CloseButton';
import { Icon, type IconName } from './Icon';
import { MenuScrim } from './MenuScrim';

/**
 * Which columns are drawn, edited one column at a time.
 *
 * ## One cell per request, and it is the reason this component exists
 *
 * `api/openapi.yaml` keeps five separate column-preference routes and says why
 * on `columns/show`: *"a body carrying every column's visibility means that
 * unticking one re-asserts the rest from whatever the page happened to hold,
 * which freezes a grid that has since gained a column. The schema refuses the
 * second field."* That is **a design comment rather than a line of code** — a
 * JSON API accepting the whole preferences object is tidier, passes review,
 * and reintroduces the exact bug the shape prevents.
 *
 * So `onShow` takes one key and one boolean. There is no shape here that could
 * carry a second column, which is the only version of this rule that survives
 * somebody tidying the component.
 *
 * ## The keyboard
 *
 * Escape closes it, claimed at `KeyLayer.Menu` from the one keyboard stack —
 * **not** a `document` listener: React attaches its own listeners at the root
 * container, so a hand-written `document.addEventListener` runs in a different
 * phase from every React handler and fires for elements React is mid-unmount.
 *
 * A click elsewhere closes it through a real element in the tree rather than a
 * global handler, for the same reason - `MenuScrim`, which is the one copy of
 * that element every menu in the console shares.
 *
 * ## Every kind of column, and the one way to add one (#232)
 *
 * A column of the kind's own, a custom one (a field of the objects) and an
 * extension's are one list to show, hide and rename: the pencil makes the name
 * a field, Enter or leaving it keeps what was typed, an empty one is the
 * column's own name, and a renamed column offers its own name back under it.
 * A custom column carries its path on hover and a × to remove it; an
 * extension's columns are a group of their own under **Extra**, each with the
 * extension it comes from. "Add column…" at the foot opens the field picker.
 *
 * ## Reset, at the foot
 *
 * Putting the columns back is a question about the columns, so it is the
 * menu's last item, under a rule, and drawn only where there is something to
 * go back from: `arranged` is the server's `ListPage.columnsCustomised`, never
 * an inference from the payload. It forgets the widths, the order **and** which
 * columns are hidden; the item's `title` says all three before the click.
 *
 * An arranged table carries a dot on Columns, with a sentence a screen reader
 * gets as a description of the trigger and never as part of its name: a
 * control whose name changes with its state is one a reader learns twice, and
 * the name is what every test finds it by.
 *
 * ## What it does not do
 *
 * Reordering and resizing. Those are done on the headings themselves
 * (`DataGrid`).
 */

export interface ColumnMenuProps<C extends Arrangeable> {
  columns: readonly C[];
  /** The operator's word for each column. */
  labelOf: (column: C) => string;
  /** One column, one call. Never a batch. */
  onShow: (key: string, visible: boolean) => void;
  /** Opens the field picker. Absent where a list offers none. */
  onAdd?: (() => void) | undefined;
  /** Renames one column; `undefined` is its own name again. Absent where a
   *  list's columns are not renamed. */
  onRename?: ((key: string, label: string | undefined) => void) | undefined;
  /** Removes a custom column. */
  onRemove?: ((key: string) => void) | undefined;
  /** A custom column's path, its hover; such a column carries a ×. */
  pathOf?: ((column: C) => string | undefined) | undefined;
  /** A renamed column's own name, offered back under it. */
  originalOf?: ((column: C) => string | undefined) | undefined;
  /** Where an extension's column comes from; such a column is listed under
   *  Extra. */
  extraOf?: ((column: C) => { origin: string; icon?: IconName | undefined } | undefined) | undefined;
  /** Forget this kind's widths, column order and hidden columns. Absent where
   *  a list's columns cannot be put back. */
  onReset?: (() => void) | undefined;
  /** Whether the server says anything is stored for this kind: the only thing
   *  that decides whether Reset, and the dot on Columns, are drawn. */
  arranged?: boolean | undefined;
}

export function ColumnMenu<C extends Arrangeable>({
  columns,
  labelOf,
  onShow,
  onAdd,
  onRename,
  onRemove,
  pathOf,
  originalOf,
  extraOf,
  onReset,
  arranged = false,
}: ColumnMenuProps<C>): ReactNode {
  const [open, setOpen] = useState(false);
  // The column whose name is being typed, if any.
  const [renaming, setRenaming] = useState<string | undefined>(undefined);
  const settled = useRef<string | undefined>(undefined);
  const trigger = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  const arrangedId = useId();
  const resettable = arranged && onReset !== undefined;

  useEscape(
    KeyLayer.Menu,
    () => {
      setOpen(false);
    },
    open && renaming === undefined,
  );
  // Escape in the name field puts the name back, and leaves the menu open.
  useEscape(
    KeyLayer.Menu,
    () => {
      settled.current = renaming;
      setRenaming(undefined);
    },
    open && renaming !== undefined,
  );

  const ordered = arrangeAll(columns);
  const own = ordered.filter((column) => extraOf?.(column) === undefined);
  const extras = ordered.filter((column) => extraOf?.(column) !== undefined);

  const rename = (key: string, typed: string): void => {
    // Enter closes the field, and the blur that follows its removal must not
    // send the name a second time.
    if (settled.current === key) return;
    settled.current = key;
    setRenaming(undefined);
    const trimmed = typed.trim();
    onRename?.(key, trimmed === '' ? undefined : trimmed);
  };

  const row = (column: C): ReactNode => {
    /*
      Two different reasons a column cannot be hidden, and they are not
      interchangeable.

      `lockedNote` is the **server's**, about this column in particular, and it
      sends the sentence. `api/openapi.yaml` says how to draw it: "the column
      menu draws it as a fact rather than as a control that refuses; a toggle
      that does nothing is worse than an explained absence."

      `isLastVisible` is **this client's**: a table with no columns is not a
      narrower table, it is a page that has lost its contents to a checkbox. It
      gets its own sentence rather than silently borrowing the server's, because
      "the last one standing" and "this one never moves" send an operator to two
      different places.
    */
    const last = isLastVisible(columns, column.key);
    const locked = column.lockedNote;
    const note = locked ?? (last ? 'The last column shown. A table needs one.' : undefined);
    const label = labelOf(column);
    const path = pathOf?.(column);
    const original = originalOf?.(column);
    const extra = extraOf?.(column);
    return (
      <li key={column.key} data-column={column.key}>
        <div className="flex items-center gap-2 rounded-sm px-1 py-1 text-sm">
          {/* The name is the box's label, so a click on it ticks; the
              buttons after it are outside, and only do what they say. */}
          <label className={`flex min-w-0 items-center gap-2 ${renaming === column.key ? '' : 'flex-1'}`}>
            <input
              type="checkbox"
              aria-label={label}
              // The box is the control, not the row, and a box has room outside
              // it for the ring.
              className={focusRing}
              checked={column.visible}
              disabled={last || locked !== undefined}
              onChange={(event) => {
                onShow(column.key, event.target.checked);
              }}
            />
            {renaming === column.key ? null : (
              <span className={`min-w-0 flex-1 truncate ${column.visible ? '' : 'text-muted'}`} title={path}>
                {label}
              </span>
            )}
            {/* Why a column is unticked on a console nobody has arranged.
                Without it an operator reads a decision of their own into a
                default they never made. */}
            {column.secondary === true && !column.visible ? (
              <span className="shrink-0 text-xs text-muted">off by default</span>
            ) : null}
            {extra === undefined ? null : (
              <span
                data-origin=""
                title={extra.origin}
                className="flex max-w-36 shrink-0 items-center gap-1 rounded-full border border-line px-1.5 text-2xs leading-4 text-muted"
              >
                <Icon name={extra.icon ?? 'extra'} className="size-3" />
                <span className="truncate">{extra.origin}</span>
              </span>
            )}
          </label>
          {renaming === column.key ? (
            <input
              aria-label={`Rename ${label}`}
              data-rename-field=""
              defaultValue={label}
              maxLength={64}
              spellCheck={false}
              autoComplete="off"
              // The field the pencil just opened.
              autoFocus
              className={`min-w-0 flex-1 rounded-sm border border-accent bg-bg px-1 text-sm ${focusRing}`}
              onKeyDown={(event) => {
                if (event.key === 'Enter') rename(column.key, event.currentTarget.value);
              }}
              onBlur={(event) => {
                rename(column.key, event.currentTarget.value);
              }}
            />
          ) : null}
          {path === undefined || onRemove === undefined ? null : (
            <CloseButton
              size="inline"
              label={`Remove ${label}`}
              onClick={() => {
                onRemove(column.key);
              }}
            />
          )}
          {onRename === undefined || renaming === column.key ? null : (
            <button
              type="button"
              aria-label={`Rename ${label}`}
              title="Rename"
              data-rename=""
              className={`shrink-0 rounded-sm p-0.5 text-muted hover:text-fg ${focusRing}`}
              onClick={() => {
                settled.current = undefined;
                setRenaming(column.key);
              }}
            >
              <Icon name="edit" className="size-3.5" />
            </button>
          )}
        </div>
        {original === undefined || onRename === undefined ? null : (
          <button
            type="button"
            data-rename-back=""
            aria-label={`Back to ${original}`}
            title={`Back to ${original}`}
            className={`mb-1 ml-6 flex items-center gap-1 rounded-sm px-1 text-xs text-muted hover:text-fg ${focusRing}`}
            onClick={() => {
              onRename(column.key, undefined);
            }}
          >
            <Icon name="refresh" className="size-3" />
            {original}
          </button>
        )}
        {note === undefined ? null : <p className="mb-1 ml-6 text-xs text-muted">{note}</p>}
      </li>
    );
  };

  return (
    // Joined to the funnel on its left: one border between them (`-ml-px`) and
    // no rounding on the shared edge, so the field, the funnel and Columns read
    // as one segmented control.
    <div className="relative -ml-px">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        aria-describedby={resettable ? arrangedId : undefined}
        ref={trigger}
        onClick={() => {
          setOpen((was) => !was);
        }}
        className={`relative ${toolbarControl} rounded-l-none text-muted ${focusRing}`}
      >
        Columns
        {resettable ? (
          <>
            <span
              aria-hidden="true"
              data-testid="table-arranged"
              className="absolute -right-0.5 -top-0.5 h-1.5 w-1.5 rounded-full bg-accent"
            />
            <span id={arrangedId} hidden>
              this table is arranged
            </span>
          </>
        ) : null}
      </button>

      {open ? (
        <>
          <MenuScrim
            onDismiss={() => {
              setRenaming(undefined);
              setOpen(false);
            }}
          />

          <div
            id={panelId}
            data-column-menu=""
            // At most the screen's width less a gutter, and scrolled where a
            // kind has more columns than the screen is tall.
            className="absolute right-0 z-20 mt-1 max-h-[70vh] w-72 max-w-[calc(100vw-1rem)] overflow-auto rounded-lg border border-line bg-panel-2 p-2 shadow-lg" // style-allow: the screen's height and width less a gutter bound a menu, no step on the scale
          >
            <ul>{own.map(row)}</ul>
            {extras.length === 0 ? null : (
              <div data-extra-columns="" className="mt-1 border-t border-line pt-1.5">
                <p className="px-1 pb-0.5 text-2xs font-semibold tracking-wide text-muted uppercase">Extra</p>
                <ul>{extras.map(row)}</ul>
              </div>
            )}
            {onAdd === undefined ? null : (
              <div className="mt-1 border-t border-line pt-1">
                <button
                  type="button"
                  data-add-column=""
                  className={`flex w-full items-center gap-2 rounded-sm px-1 py-1 text-left text-sm text-accent hover:bg-panel ${focusRing}`}
                  onClick={() => {
                    setOpen(false);
                    // On Columns before the picker opens: the dialog gives the
                    // focus back to what held it, so it comes back here.
                    trigger.current?.focus();
                    onAdd();
                  }}
                >
                  <span aria-hidden="true" className="w-4 text-center">
                    +
                  </span>
                  Add column…
                </button>
              </div>
            )}
            {resettable ? (
              <div className="mt-1 border-t border-line pt-1">
                <button
                  type="button"
                  data-reset-columns=""
                  title="Forget this table's column widths, its column order and which columns are hidden"
                  className={`flex w-full items-center gap-2 rounded-sm px-1 py-1 text-left text-sm hover:bg-panel ${focusRing}`}
                  onClick={() => {
                    setRenaming(undefined);
                    setOpen(false);
                    // The item goes with the menu: the focus goes back to
                    // Columns, as an overflow menu's choice puts it back on
                    // its trigger, rather than to the page's body.
                    trigger.current?.focus();
                    onReset();
                  }}
                >
                  <span aria-hidden="true" className="w-4 text-center">
                    ↺
                  </span>
                  Reset columns
                </button>
              </div>
            ) : null}
          </div>
        </>
      ) : null}
    </div>
  );
}
