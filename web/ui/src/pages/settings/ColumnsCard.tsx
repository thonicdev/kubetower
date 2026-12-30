import { useIsFetching, useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useLocation } from 'react-router';

import {
  exportColumns,
  importColumns,
  queryKeys,
  resetColumns,
  useClusters,
  usePreferences,
  type ColumnImport,
  type KindColumns,
} from '../../api';
import { clusterPath } from '../../clusters/clusterPath';
import { btnPrimary, btnSecondary } from '../../components/buttons';
import { smallTouch } from '../../components/smallTouch';
import { Dialog } from '../../components/Dialog';
import { DialogFoot } from '../../components/DialogFoot';
import { KeyLayer } from '../../keyboard/layers';
import { CARD, SettingLine } from './SettingLine';

/** The place of the card on General: where `/settings/columns` leads. */
export const COLUMNS_HASH = '#columns';

/** The keys that move a page, or what has the keyboard in it. */
const MOVING_KEYS: ReadonlySet<string> = new Set(['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' ', 'Tab']);

/** What says that a person is at work on the page: the wheel, a finger that
 *  moves, a press - the scrollbar's too - and a key that moves the page. */
const ACTS = ['wheel', 'touchmove', 'pointerdown', 'keydown'] as const;

/** The arrival at the columns that is over, by its entry in the history. Kept
 *  out of the card: a failed read of the settings takes the card away, and the
 *  next good one draws another. */
let arrived: string | undefined;

/**
 * Settings › General's Columns (#283): every kind whose columns were changed,
 * one layout for every cluster, with a way to its list, a reset, and the whole
 * set saved to a file or read back from one.
 *
 * **Reset here is the list's Reset**: the kind forgets its widths, order,
 * hidden columns and headings, as Reset at the foot of Columns does. Nothing is ever
 * written to a cluster: these are the console's own preferences.
 *
 * **An import says what it changes before it does.** The file is read by the
 * console first, with nothing written, and the dialog lists each layout it
 * would add or replace; Import writes it. A file that is not an export is
 * refused whole, with the console's reason, and nothing changes.
 */
interface Row {
  kind: string;
  columns: KindColumns;
}

export function ColumnsCard({ cluster }: { cluster?: string | undefined }): ReactNode {
  const preferences = usePreferences();
  const clusters = useClusters();
  const client = useQueryClient();
  const refresh = (): Promise<unknown> =>
    Promise.all([
      client.invalidateQueries({ queryKey: queryKeys.preferences }),
      // Every list is drawn from the stored layout, the Helm list included.
      client.invalidateQueries({ queryKey: ['resources'] }),
      client.invalidateQueries({ queryKey: ['helm'] }),
    ]);

  const listed = clusters.data?.state === 'ok' ? clusters.data.items : [];
  // Where Open leads to a shared layout's list: the cluster Settings was opened
  // for, else the first one.
  const target = cluster ?? listed[0]?.name;

  const columns = preferences.data?.columns;
  const rows: Row[] = [];
  for (const [kind, kept] of Object.entries(columns?.kinds ?? {})) rows.push({ kind, columns: kept });
  rows.sort((a, b) => a.kind.localeCompare(b.kind));

  const [failed, setFailed] = useState<string | undefined>(undefined);
  const reset = useMutation({
    mutationFn: (row: Row) => resetColumns(row.kind),
    onMutate: () => {
      setFailed(undefined);
    },
    onError: (error) => {
      setFailed(error.message);
    },
    onSettled: refresh,
  });
  const exported = useMutation({
    mutationFn: exportColumns,
    onSuccess: (text) => {
      save(text);
    },
    onError: (error) => {
      setFailed(error.message);
    },
  });

  const picker = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<{ file: string; answer: ColumnImport } | undefined>(undefined);
  const read = useMutation({
    mutationFn: async (file: File) => {
      const text = await file.text();
      return { file: text, answer: await importColumns(text, false) };
    },
    onSuccess: (got) => {
      setFailed(undefined);
      setPreview(got);
    },
    onError: (error) => {
      setFailed(error.message);
    },
  });
  const apply = useMutation({
    mutationFn: (file: string) => importColumns(file, true),
    onSuccess: () => {
      setPreview(undefined);
    },
    onSettled: refresh,
  });

  // Opened at the columns: the card is brought on the screen, and again each
  // time something of the page is read for the first time. A second after the
  // last of these reads it is left alone, and at once where a person is at work
  // on the page. A read made again, as while an update downloads, does not
  // count, nor does one that fails each time.
  const card = useRef<HTMLElement>(null);
  const { hash, key: entry } = useLocation();
  const asked = hash === COLUMNS_HASH;
  const pending = preferences.isPending;
  const reading = useIsFetching({ predicate: ({ state }) => state.dataUpdateCount + state.errorUpdateCount === 0 });
  useEffect(() => {
    if (!asked) return undefined;
    const leave = (event: Event): void => {
      if (event instanceof KeyboardEvent && !MOVING_KEYS.has(event.key)) return;
      arrived = entry;
    };
    for (const act of ACTS) window.addEventListener(act, leave, { capture: true, passive: true });
    return () => {
      for (const act of ACTS) window.removeEventListener(act, leave, { capture: true });
    };
  }, [asked, entry]);
  useEffect(() => {
    if (!asked || arrived === entry) return undefined;
    card.current?.scrollIntoView({ block: 'nearest' });
    if (reading > 0) return undefined;
    const settled = setTimeout(() => {
      arrived = entry;
    }, 1000);
    return () => {
      clearTimeout(settled);
    };
  }, [asked, entry, reading]);

  return (
    <section ref={card} data-settings="columns" className={CARD}>
      <div className="flex flex-wrap items-center gap-2 pb-1.5">
        <h2 className="mr-auto text-base font-medium">Columns</h2>
        <button
          type="button"
          className={`${btnSecondary} ${smallTouch}`}
          disabled={exported.isPending}
          title="Save every kind's columns to a file"
          onClick={() => {
            setFailed(undefined);
            exported.mutate();
          }}
        >
          Export
        </button>
        <button
          type="button"
          className={`${btnSecondary} ${smallTouch}`}
          disabled={read.isPending}
          title="Read a file saved by Export; what it changes is shown before anything is written"
          onClick={() => picker.current?.click()}
        >
          Import…
        </button>
        <input
          ref={picker}
          type="file"
          accept="application/json,.json"
          className="hidden"
          aria-hidden="true"
          tabIndex={-1}
          onChange={(event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = '';
            if (file !== undefined) read.mutate(file);
          }}
        />
      </div>
      {failed === undefined ? null : (
        <p role="alert" className="text-xs text-bad">
          {failed}
        </p>
      )}

      {pending ? (
        <p role="status" className="py-1.5 text-sm text-muted">
          …
        </p>
      ) : rows.length === 0 ? (
        <p role="status" className="py-1.5 text-sm text-muted">
          None changed
        </p>
      ) : (
        rows.map((row) => {
          const busy = reset.isPending && reset.variables.kind === row.kind;
          return (
            <SettingLine key={row.kind} name={row.kind} badge={<Summary columns={row.columns} />} data-columns-kind={row.kind}>
              {target === undefined ? null : (
                <Link to={`${clusterPath(target)}/${encodeURIComponent(row.kind)}`} title={`Open the ${row.kind} list`} className={`${btnSecondary} ${smallTouch}`}>
                  Open
                </Link>
              )}
              <button
                type="button"
                className={`${btnSecondary} ${smallTouch}`}
                disabled={busy}
                aria-busy={busy}
                title="Forget the widths, order, hidden columns and headings of this kind"
                onClick={() => {
                  reset.mutate(row);
                }}
              >
                Reset
              </button>
            </SettingLine>
          );
        })
      )}

      {preview === undefined ? null : (
        <ImportPreview
          preview={preview.answer}
          applying={apply.isPending}
          failed={apply.error?.message}
          onApply={() => {
            apply.mutate(preview.file);
          }}
          onClose={() => {
            setPreview(undefined);
          }}
        />
      )}
    </section>
  );
}

/** What a layout holds, in counts: hidden, custom and renamed columns. */
function Summary({ columns }: { columns: KindColumns }): ReactNode {
  const cells = columns.cells ?? [];
  const hidden = cells.filter((cell) => cell.visible === false).length;
  const renamed = cells.filter((cell) => cell.label !== undefined && cell.label !== '').length;
  const custom = columns.fields?.length ?? 0;
  const parts = [
    hidden > 0 ? `${String(hidden)} hidden` : undefined,
    custom > 0 ? `${String(custom)} added` : undefined,
    renamed > 0 ? `${String(renamed)} renamed` : undefined,
  ].filter((part) => part !== undefined);
  return <span className="text-xs text-muted tabular-nums">{parts.length === 0 ? 'arranged' : parts.join(' · ')}</span>;
}

const WHAT: Readonly<Record<string, string>> = {
  add: 'Added',
  replace: 'Replaced',
  same: 'Unchanged',
  density: 'Replaced',
};

/** What an import will change, before it does. */
function ImportPreview({
  preview,
  applying,
  failed,
  onApply,
  onClose,
}: {
  preview: ColumnImport;
  applying: boolean;
  failed: string | undefined;
  onApply: () => void;
  onClose: () => void;
}): ReactNode {
  const changing = preview.changes.filter((change) => change.what !== 'same').length;
  return (
    <Dialog title="Import columns" onClose={onClose} layer={KeyLayer.Dialog}>
      <ul aria-label="What the file changes" className="flex max-h-80 flex-col gap-1 overflow-y-auto text-sm">
        {preview.changes.map((change) => (
          <li
            key={`${change.what}\u0000${change.kind}`}
            data-change={change.what}
            className="flex flex-wrap items-center gap-2"
          >
            <span className="w-20 shrink-0 text-xs text-muted">{WHAT[change.what] ?? change.what}</span>
            {change.what === 'density' ? (
              // The row height has no kind: one setting for every table.
              <span className="min-w-0 flex-1">Row height</span>
            ) : (
              <span className="min-w-0 flex-1 truncate font-mono" title={change.kind}>
                {change.kind}
              </span>
            )}
          </li>
        ))}
      </ul>
      {failed === undefined ? null : (
        <p role="alert" className="text-xs text-bad">
          {failed}
        </p>
      )}
      <DialogFoot cancel={{ onClick: onClose }}>
        <button
          type="button"
          className={btnPrimary}
          disabled={applying || changing === 0}
          aria-busy={applying}
          title={changing === 0 ? 'The file changes nothing' : undefined}
          onClick={onApply}
        >
          Import {changing}
        </button>
      </DialogFoot>
    </Dialog>
  );
}

/** Save the export as a file, as the log pane saves a log. */
function save(text: string): void {
  const stamp = new Date().toISOString().replace(/:/g, '-');
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `kubetower-columns-${stamp}.json`;
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => {
    URL.revokeObjectURL(url);
  }, 60_000);
}

