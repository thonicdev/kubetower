import { useId, useMemo, useState, type ReactNode } from 'react';

import type { FieldNode, PrinterColumn } from '../../api';
import { btnPrimary, btnSecondary } from '../../components/buttons';
import { Dialog, dialogFoot } from '../../components/Dialog';
import { focusRing } from '../../focus';
import { KeyLayer } from '../../keyboard/layers';
import {
  RENDER_LABEL,
  RENDER_SAMPLE,
  RENDERS,
  defaultHeading,
  fieldKey,
  fieldParam,
  narrowTree,
  rendersFor,
  useFieldTree,
  type CustomField,
  type Render,
} from './customColumns';

/**
 * The field picker (#232): the fields of the kind's objects as the server read
 * them from the list - names, types and on how many objects each is set, never a
 * value - a search, how the chosen field is drawn, and its heading. A CRD's
 * printer columns come first, each added in one click. A few cells of the
 * chosen field are previewed, except on Secrets.
 */
export function FieldPicker({
  cluster,
  kind,
  label,
  namespaces,
  existing,
  secret: secretKind,
  onAdd,
  onClose,
}: {
  cluster: string;
  kind: string;
  /** The kind's name, for the title. */
  label: string;
  /** The namespaces the list is narrowed to: the tree reads the same objects. */
  namespaces: readonly string[];
  /** The keys of the columns the table has, a custom one's included. */
  existing: ReadonlySet<string>;
  /** The kind is the core Secrets, by the list's own answer (any alias). */
  secret?: boolean | undefined;
  onAdd: (field: CustomField, heading: string) => void;
  onClose: () => void;
}): ReactNode {
  const tree = useFieldTree(cluster, kind, namespaces, undefined);
  const data = tree.data?.state === 'ok' ? tree.data.data : undefined;
  const [query, setQuery] = useState('');
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set(['.metadata', '.spec', '.status']));
  const [chosen, setChosen] = useState<FieldNode | undefined>(undefined);
  const [render, setRender] = useState<Render>('value');
  const [heading, setHeading] = useState('');
  const [added, setAdded] = useState<ReadonlySet<string>>(() => new Set());
  const headingId = useId();

  // A Secret's cells are never previewed: the server would not answer, and
  // asking is a read for nothing.
  const secret = secretKind ?? (kind === 'secrets' || kind === 'secret');
  const previewed = chosen === undefined || secret ? undefined : fieldParam({ render, path: chosen.path });
  const preview = useFieldTree(cluster, kind, namespaces, previewed);
  const previewCells =
    previewed !== undefined && preview.data?.state === 'ok' ? (preview.data.data.preview ?? []) : [];

  const fields = useMemo(() => narrowTree(data?.fields ?? [], query), [data, query]);
  const taken = (key: string): boolean => existing.has(key) || added.has(key);

  function choose(node: FieldNode): void {
    setChosen(node);
    setRender(rendersFor(node)[0] ?? 'present');
    setHeading(defaultHeading(node.path));
  }

  function add(field: CustomField, title: string): void {
    onAdd(field, title);
    setAdded((was) => new Set([...was, fieldKey(field)]));
  }

  const needle = query.trim().toLowerCase();
  const searching = needle !== '';
  const printers = (data?.printerColumns ?? []).filter((column) =>
    searching ? `${column.name} ${column.jsonPath}`.toLowerCase().includes(needle) : true,
  );
  const input = `w-full rounded-md border border-line bg-panel-2 px-2 py-1 text-sm text-fg ${focusRing}`;
  const heading2 = 'text-2xs font-semibold tracking-wide text-muted uppercase';

  return (
    <Dialog title={`Add column · ${label}`} onClose={onClose} layer={KeyLayer.Dialog} size="wide">
      <div data-field-picker="" className="flex flex-col gap-3">
        <input
          type="search"
          value={query}
          placeholder="Search fields"
          aria-label="Search fields"
          spellCheck={false}
          autoComplete="off"
          className={`${input} font-mono`}
          onChange={(event) => {
            setQuery(event.target.value);
          }}
        />

        <div className="flex gap-3 max-sm:flex-col">
          <div className="min-w-0 flex-1">
            {printers.length === 0 ? null : (
              <section data-printer-columns="" className="mb-2">
                <h3 className={`mb-1 ${heading2}`}>Printer columns</h3>
                <ul className="rounded-md border border-line">
                  {printers.map((column) => (
                    <PrinterRow
                      key={`${column.name}|${column.jsonPath}`}
                      column={column}
                      shown={column.shown || taken(fieldKey({ render: 'value', path: column.jsonPath }))}
                      onAdd={() => {
                        add({ render: 'value', path: column.jsonPath }, column.name);
                      }}
                    />
                  ))}
                </ul>
              </section>
            )}

            <h3 className={`mb-1 ${heading2}`}>
              Fields
              {data === undefined ? null : (
                <span
                  data-sampled=""
                  className="ml-2 font-normal tracking-normal normal-case"
                  title={`${String(data.sampled)} of ${String(data.of)} ${label}`}
                >
                  {data.sampled}/{data.of}
                </span>
              )}
            </h3>
            <div className="h-88 overflow-auto rounded-md border border-line py-1 font-mono text-xs max-sm:h-64">
              {tree.isPending ? (
                <p className="px-2 py-1 text-muted">…</p>
              ) : data === undefined ? (
                <p
                  className="px-2 py-1 text-bad"
                  title={tree.data !== undefined && tree.data.state !== 'ok' ? tree.data.reason.message : undefined}
                >
                  Fields unreadable
                </p>
              ) : fields.length === 0 ? (
                <p className="px-2 py-1 text-muted">{searching ? 'No match' : 'No fields'}</p>
              ) : (
                <Tree
                  nodes={fields}
                  depth={0}
                  open={open}
                  forceOpen={searching}
                  query={needle}
                  chosen={chosen?.path}
                  of={data.sampled}
                  onToggle={(path) => {
                    setOpen((was) => {
                      const next = new Set(was);
                      if (next.has(path)) next.delete(path);
                      else next.add(path);
                      return next;
                    });
                  }}
                  onChoose={choose}
                />
              )}
            </div>
          </div>

          <aside data-field-choice="" className="flex w-64 shrink-0 flex-col gap-3 max-sm:w-full">
            {chosen === undefined ? (
              <p className="rounded-md border border-dashed border-line px-2 py-6 text-center text-xs text-muted">—</p>
            ) : (
              <>
                <div>
                  <div className={heading2}>Field</div>
                  <code className="block text-xs break-all text-fg" data-chosen-path="">
                    {chosen.path}
                  </code>
                </div>
                <fieldset>
                  <legend className={`mb-1 ${heading2}`}>Show as</legend>
                  <div role="radiogroup" className="flex flex-col gap-1">
                    {RENDERS.map((each) => {
                      const offered = rendersFor(chosen).includes(each);
                      return (
                        <label
                          key={each}
                          data-render={each}
                          className={`flex items-center gap-2 rounded-md border px-2 py-1 text-sm ${
                            render === each ? 'border-accent bg-accent/10 text-fg' : 'border-line text-muted'
                          } ${offered ? 'cursor-pointer hover:text-fg' : 'cursor-not-allowed opacity-40'}`}
                        >
                          <input
                            type="radio"
                            name="render"
                            className={focusRing}
                            checked={render === each}
                            disabled={!offered}
                            onChange={() => {
                              setRender(each);
                            }}
                          />
                          <span className="flex-1">{RENDER_LABEL[each]}</span>
                          <span className="font-mono text-xs text-muted">{RENDER_SAMPLE[each]}</span>
                        </label>
                      );
                    })}
                  </div>
                </fieldset>
                <label htmlFor={headingId} className={`flex flex-col gap-1 ${heading2}`}>
                  Heading
                  <input
                    id={headingId}
                    value={heading}
                    maxLength={64}
                    spellCheck={false}
                    autoComplete="off"
                    className={`${input} font-sans font-normal tracking-normal normal-case`}
                    onChange={(event) => {
                      setHeading(event.target.value);
                    }}
                  />
                </label>
                {previewCells.length === 0 ? null : (
                  <div data-preview="">
                    <div className={heading2}>Preview</div>
                    <ul className="font-mono text-xs">
                      {previewCells.map((cell) => (
                        <li
                          key={`${cell.namespace ?? ''}/${cell.name}`}
                          className="flex gap-2"
                          title={cell.namespace === undefined ? cell.name : `${cell.namespace}/${cell.name}`}
                        >
                          <span className="w-24 shrink-0 truncate text-muted">{cell.name}</span>
                          <span className="min-w-0 flex-1 truncate text-fg">{cell.text}</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </>
            )}
          </aside>
        </div>

        <div className={`flex justify-end gap-2 ${dialogFoot}`}>
          <button type="button" className={btnSecondary} onClick={onClose}>
            Done
          </button>
          <button
            type="button"
            data-add-field=""
            className={btnPrimary}
            disabled={chosen === undefined || taken(fieldKey({ render, path: chosen.path }))}
            onClick={() => {
              if (chosen === undefined) return;
              const title = heading.trim() === '' ? defaultHeading(chosen.path) : heading.trim();
              add({ render, path: chosen.path }, title);
              setChosen(undefined);
            }}
          >
            Add column
          </button>
        </div>
      </div>
    </Dialog>
  );
}

const TYPE_LABEL: Readonly<Record<FieldNode['type'], string>> = {
  string: 'str',
  integer: 'int',
  number: 'num',
  boolean: 'bool',
  object: '{}',
  array: '[]',
  map: 'map',
};

function Tree({
  nodes,
  depth,
  open,
  forceOpen,
  query,
  chosen,
  of,
  onToggle,
  onChoose,
}: {
  nodes: readonly FieldNode[];
  depth: number;
  open: ReadonlySet<string>;
  forceOpen: boolean;
  query: string;
  chosen: string | undefined;
  of: number;
  onToggle: (path: string) => void;
  onChoose: (node: FieldNode) => void;
}): ReactNode {
  return (
    <ul role={depth === 0 ? 'tree' : 'group'}>
      {nodes.map((node) => {
        const parent = node.children !== undefined && node.children.length > 0;
        const expanded = parent && (forceOpen || open.has(node.path));
        const selected = chosen === node.path;
        return (
          <li key={node.path} role="treeitem" aria-expanded={parent ? expanded : undefined} aria-selected={selected}>
            <div
              className={`flex items-center gap-1 pr-2 ${selected ? 'bg-accent/15 text-fg' : 'hover:bg-panel-2'}`}
              style={{ paddingLeft: `${String(4 + depth * 14)}px` }} // style-allow: the tree's indentation is per depth
            >
              <button
                type="button"
                tabIndex={-1}
                aria-label={expanded ? `Collapse ${node.name}` : `Expand ${node.name}`}
                className={`w-4 shrink-0 text-muted ${parent ? '' : 'invisible'}`}
                onClick={() => {
                  onToggle(node.path);
                }}
              >
                {expanded ? '▾' : '▸'}
              </button>
              <button
                type="button"
                data-field={node.path}
                aria-label={node.name}
                title={node.path}
                className={`min-w-0 flex-1 truncate py-0.5 text-left ${focusRing}`}
                onClick={() => {
                  onChoose(node);
                }}
                onDoubleClick={() => {
                  if (parent) onToggle(node.path);
                }}
              >
                <Highlight text={node.name} query={query} />
              </button>
              <span className="shrink-0 text-2xs text-muted">{TYPE_LABEL[node.type]}</span>
              <span
                data-seen=""
                className={`w-10 shrink-0 text-right text-2xs ${node.seen < of ? 'text-warn' : 'text-muted'}`}
                title={`${String(node.seen)} of ${String(of)}`}
              >
                {node.seen}/{of}
              </span>
            </div>
            {expanded && node.children !== undefined ? (
              <Tree
                nodes={node.children}
                depth={depth + 1}
                open={open}
                forceOpen={forceOpen}
                query={query}
                chosen={chosen}
                of={of}
                onToggle={onToggle}
                onChoose={onChoose}
              />
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}

function Highlight({ text, query }: { text: string; query: string }): ReactNode {
  if (query === '') return text;
  const at = text.toLowerCase().indexOf(query);
  if (at < 0) return text;
  return (
    <>
      {text.slice(0, at)}
      <mark className="rounded-sm bg-accent/30 text-fg">{text.slice(at, at + query.length)}</mark>
      {text.slice(at + query.length)}
    </>
  );
}

function PrinterRow({ column, shown, onAdd }: { column: PrinterColumn; shown: boolean; onAdd: () => void }): ReactNode {
  return (
    <li className="flex items-center gap-2 border-b border-line px-2 py-1 last:border-b-0" title={column.description}>
      <span className="w-32 shrink-0 truncate text-sm max-sm:w-20">{column.name}</span>
      <code className="min-w-0 flex-1 truncate text-xs text-muted">{column.jsonPath}</code>
      <span className="shrink-0 text-2xs text-muted max-sm:hidden">{column.type}</span>
      {column.priority > 0 ? (
        <span className="shrink-0 rounded-sm border border-line px-1 text-2xs text-muted" title="kubectl -o wide">
          wide
        </span>
      ) : null}
      {shown ? (
        <span className="w-12 shrink-0 text-center text-xs text-ok" title="In the table" data-printer-shown="">
          ✓
        </span>
      ) : (
        <button
          type="button"
          className={`${btnSecondary} w-12 shrink-0`}
          onClick={onAdd}
          data-add-printer={column.jsonPath}
        >
          Add
        </button>
      )}
    </li>
  );
}
