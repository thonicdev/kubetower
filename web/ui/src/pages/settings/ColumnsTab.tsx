import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router';

import {
  exportColumns,
  importColumns,
  queryKeys,
  resetColumns,
  setColumnScope,
  useClusters,
  usePreferences,
  type ColumnImport,
  type KindColumns,
} from '../../api';
import { clusterPath } from '../../clusters/clusterPath';
import { btnPrimary, btnSecondary } from '../../components/buttons';
import { Dialog } from '../../components/Dialog';
import { KeyLayer } from '../../keyboard/layers';

/**
 * Settings › Columns (#283): every kind whose columns were changed, shared by
 * every cluster or kept by one cluster for itself, with a way to its list, a
 * reset, and the whole set saved to a file or read back from one.
 *
 * **Reset here is the list's Reset.** A shared layout forgets its widths, order,
 * hidden columns and headings, as the `⋯` menu's Reset does; a cluster's own
 * layout is taken away, and that cluster reads the shared one again. Nothing
 * is ever written to a cluster: these are the console's own preferences.
 *
 * **An import says what it changes before it does.** The file is read by the
 * console first, with nothing written, and the dialog lists each layout it
 * would add or replace; Import writes it. A file that is not an export is
 * refused whole, with the console's reason, and nothing changes.
 */
interface Row {
  kind: string;
  /** The cluster that keeps this layout for itself; absent for the shared one. */
  cluster?: string;
  columns: KindColumns;
}

export function ColumnsTab({ cluster }: { cluster?: string | undefined }): ReactNode {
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
  const labelOf = (name: string): string => listed.find((one) => one.name === name)?.label ?? name;
  // Where Edit opens a shared layout's list: the cluster Settings was opened
  // for, else the first one.
  const target = cluster ?? listed[0]?.name;

  const columns = preferences.data?.columns;
  const rows: Row[] = [];
  for (const [kind, kept] of Object.entries(columns?.kinds ?? {})) rows.push({ kind, columns: kept });
  for (const [own, kinds] of Object.entries(columns?.clusters ?? {})) {
    for (const [kind, kept] of Object.entries(kinds)) rows.push({ kind, cluster: own, columns: kept });
  }
  rows.sort((a, b) => a.kind.localeCompare(b.kind) || (a.cluster ?? '').localeCompare(b.cluster ?? ''));

  const [failed, setFailed] = useState<string | undefined>(undefined);
  const reset = useMutation({
    mutationFn: (row: Row) =>
      row.cluster === undefined ? resetColumns(row.kind) : setColumnScope(row.kind, row.cluster, false),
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

  return (
    <section aria-label="Columns" className="flex max-w-5xl flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          className={btnSecondary}
          disabled={exported.isPending}
          title="Save every kind's columns, shared and per cluster, to a file"
          onClick={() => {
            setFailed(undefined);
            exported.mutate();
          }}
        >
          Export
        </button>
        <button
          type="button"
          className={btnSecondary}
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

      {preferences.isPending ? (
        <p role="status" className="text-sm text-muted">
          Reading the columns…
        </p>
      ) : rows.length === 0 ? (
        <p role="status" className="text-sm text-muted">
          No kind has its own columns.
        </p>
      ) : (
        <ul className="flex flex-col divide-y divide-line rounded-lg border border-line bg-panel-2">
          {rows.map((row) => {
            const on = row.cluster ?? target;
            const busy = reset.isPending && reset.variables.kind === row.kind && reset.variables.cluster === row.cluster;
            return (
              <li
                key={`${row.kind}\u0000${row.cluster ?? ''}`}
                data-columns-kind={row.kind}
                data-columns-cluster={row.cluster ?? ''}
                className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
              >
                {/* Its own line on a phone, so the badge and the counts never
                    cut the kind's name. */}
                <span className="min-w-0 basis-full truncate font-mono text-sm sm:flex-1 sm:basis-auto" title={row.kind}>
                  {row.kind}
                </span>
                <ScopeBadge cluster={row.cluster} label={row.cluster === undefined ? undefined : labelOf(row.cluster)} />
                <Summary columns={row.columns} />
                <span className="flex gap-2">
                  {on === undefined ? null : (
                    <Link
                      to={`${clusterPath(on)}/${encodeURIComponent(row.kind)}`}
                      title={`Open the ${row.kind} list${row.cluster === undefined ? '' : ` on ${labelOf(row.cluster)}`}`}
                      className={btnSecondary}
                    >
                      Edit
                    </Link>
                  )}
                  <button
                    type="button"
                    className={btnSecondary}
                    disabled={busy}
                    aria-busy={busy}
                    title={
                      row.cluster === undefined
                        ? 'Forget the widths, order, hidden columns and headings of this kind'
                        : `Forget ${labelOf(row.cluster)}'s own columns; it uses the shared ones again`
                    }
                    onClick={() => {
                      reset.mutate(row);
                    }}
                  >
                    Reset
                  </button>
                </span>
              </li>
            );
          })}
        </ul>
      )}

      {preview === undefined ? null : (
        <ImportPreview
          preview={preview.answer}
          labelOf={labelOf}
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

/** Whose layout a row is: every cluster's, or one cluster's own. */
function ScopeBadge({ cluster, label }: { cluster?: string | undefined; label?: string | undefined }): ReactNode {
  return cluster === undefined ? (
    <span data-scope="shared" className="rounded-full border border-line px-2 py-0.5 text-2xs text-muted">
      All clusters
    </span>
  ) : (
    <span
      data-scope="cluster"
      title={cluster}
      className="max-w-48 truncate rounded-full border border-accent px-2 py-0.5 text-2xs text-fg"
    >
      {label ?? cluster} only
    </span>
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
  labelOf,
  applying,
  failed,
  onApply,
  onClose,
}: {
  preview: ColumnImport;
  labelOf: (cluster: string) => string;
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
            key={`${change.what}\u0000${change.kind}\u0000${change.cluster ?? ''}`}
            data-change={change.what}
            className="flex flex-wrap items-center gap-2"
          >
            <span className="w-20 shrink-0 text-xs text-muted">{WHAT[change.what] ?? change.what}</span>
            {change.what === 'density' ? (
              // The row height has no kind: one setting for every table.
              <span className="min-w-0 flex-1">Row height</span>
            ) : (
              <>
                <span className="min-w-0 flex-1 truncate font-mono" title={change.kind}>
                  {change.kind}
                </span>
                <ScopeBadge
                  cluster={change.cluster}
                  label={change.cluster === undefined ? undefined : labelOf(change.cluster)}
                />
              </>
            )}
          </li>
        ))}
      </ul>
      {failed === undefined ? null : (
        <p role="alert" className="text-xs text-bad">
          {failed}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <button type="button" className={btnSecondary} onClick={onClose}>
          Cancel
        </button>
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
      </div>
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

