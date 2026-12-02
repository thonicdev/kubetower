import { useQuery } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';

import {
  getFields,
  useCapabilities,
  useKeepsPreferences,
  usePreferences,
  type Column,
  type ColumnField,
  type FieldNode,
} from '../../api';
import { columnMemory, FIELD_PREFIX, subscribeToColumnMemory } from './columnMemory';

/**
 * Custom columns (#232): a field of the kind's objects, drawn as a column of its
 * own. The server projects it on every read (`?field=<render>:<JSONPath>`) into
 * one cell per row under the key `f:<render>:<JSONPath>`, and keeps nothing per
 * request: the client sends the columns it wants. Which ones a kind has is kept
 * with its other column choices - `internal/columns` where the console keeps
 * preferences, `columnMemory` in this browser where it does not.
 */

export type Render = 'value' | 'count' | 'present' | 'per-container';

export const RENDERS: readonly Render[] = ['value', 'count', 'present', 'per-container'];

export const RENDER_LABEL: Readonly<Record<Render, string>> = {
  value: 'Value',
  count: 'Count',
  present: 'Present',
  'per-container': 'Per container',
};

/** What each rendering looks like in a cell: shapes, never a value read. */
export const RENDER_SAMPLE: Readonly<Record<Render, string>> = {
  value: 'Always',
  count: '3',
  present: '✓',
  'per-container': 'app: Always',
};

export interface CustomField {
  readonly render: Render;
  /** JSONPath from the object's root, `.spec.template.spec.containers[*].env`. */
  readonly path: string;
}

export function fieldKey(field: Pick<CustomField, 'render' | 'path'>): string {
  return `${FIELD_PREFIX}${field.render}:${field.path}`;
}

export function fieldParam(field: Pick<CustomField, 'render' | 'path'>): string {
  return `${field.render}:${field.path}`;
}

/** Whether a column is a custom one, by its key. */
export function isFieldKey(key: string): boolean {
  return key.startsWith(FIELD_PREFIX);
}

/** Whether a column is an extension's, `x.<extension>.<column>`. */
export function isExtraKey(key: string): boolean {
  return /^x\.[^.]+\.[^ ]+$/.test(key);
}

/** The field's own name: its last named segment, or the key a bracket names.
 *  The server's `fieldpath.Heading`. */
export function defaultHeading(path: string): string {
  let depth = 0;
  let cut = -1;
  for (let at = 0; at < path.length; at++) {
    const char = path[at];
    if (char === '[' || char === '(') depth++;
    else if (char === ']' || char === ')') depth--;
    else if (char === '.' && depth === 0) cut = at;
  }
  const last = path.slice(cut + 1);
  const bracket = /\['((?:[^'\\]|\\.)*)'\]$/.exec(last);
  if (bracket?.[1] !== undefined) return bracket[1].replace(/\\(.)/g, '$1');
  const at = last.indexOf('[');
  const name = at < 0 ? last : last.slice(0, at);
  return name === '' ? path : name;
}

/** What a field can be drawn as: a scalar's value, a list's or a map's count,
 *  anything's presence, a scalar under a list of containers per container. */
export function rendersFor(node: Pick<FieldNode, 'type' | 'path'>): readonly Render[] {
  const scalar = node.type !== 'object' && node.type !== 'array' && node.type !== 'map';
  const out: Render[] = [];
  if (scalar) out.push('value');
  if (node.type === 'array' || node.type === 'map') out.push('count');
  out.push('present');
  if (scalar && node.path.includes('[*]')) out.push('per-container');
  return out;
}

/** The tree narrowed to the fields whose name holds the query, ancestors kept. */
export function narrowTree(nodes: readonly FieldNode[], query: string): readonly FieldNode[] {
  const needle = query.trim().toLowerCase();
  if (needle === '') return nodes;
  const out: FieldNode[] = [];
  for (const node of nodes) {
    const children = node.children === undefined ? [] : narrowTree(node.children, needle);
    if (node.name.toLowerCase().includes(needle) || children.length > 0) {
      out.push(children.length > 0 ? { ...node, children: [...children] } : node);
    }
  }
  return out;
}

export function useFieldTree(
  cluster: string,
  kind: string,
  namespaces: readonly string[],
  preview: string | undefined,
) {
  return useQuery({
    queryKey: ['fields', cluster, kind, [...namespaces].sort().join(','), preview ?? ''] as const,
    staleTime: 60_000,
    queryFn: ({ signal }) =>
      getFields(cluster, kind, { namespace: namespaces.length === 0 ? undefined : namespaces, preview }, signal),
  });
}

function asRender(value: string): Render | undefined {
  return (RENDERS as readonly string[]).includes(value) ? (value as Render) : undefined;
}

function known(fields: readonly ColumnField[] | readonly { render: string; path: string }[] | undefined): CustomField[] {
  const out: CustomField[] = [];
  for (const field of fields ?? []) {
    const render = asRender(field.render);
    if (render !== undefined) out.push({ render, path: field.path });
  }
  return out;
}

/**
 * A kind's custom columns, and whether they are known yet.
 *
 * Where the console keeps preferences they are in `GET /api/preferences`, and
 * the list waits for it (`ready`), so a reload reads the list once, with its
 * columns, rather than once without and again with. Where it keeps none they
 * are in this browser's column memory, known at once.
 */
export function useCustomFields(
  kind: string | undefined,
  cluster?: string,
): { fields: readonly CustomField[]; ready: boolean } {
  const keeps = useKeepsPreferences();
  const capabilities = useCapabilities();
  const preferences = usePreferences();
  const memory = useSyncExternalStore(subscribeToColumnMemory, columnMemory, columnMemory);
  if (kind === undefined) return { fields: NONE, ready: true };
  if (!keeps) return { fields: known(memory.kinds[kind]?.fields), ready: true };
  // A failed read keeps nothing to ask for: the list is read without them.
  const ready = !capabilities.isPending && !preferences.isPending;
  // Read defensively: an older console's answer, or a malformed one, carries no
  // `kinds`, and that is no custom column rather than a page that fails.
  const kinds = preferences.data?.columns.kinds as Partial<Record<string, { fields?: readonly ColumnField[] }>> | undefined;
  // A cluster's own layout of the kind, where it keeps one, holds its own
  // custom columns (#283).
  const own = cluster === undefined ? undefined : preferences.data?.columns.clusters?.[cluster]?.[kind];
  return { fields: known(own === undefined ? kinds?.[kind]?.fields : own.fields), ready };
}

const NONE: readonly CustomField[] = [];

/** The field a column reads, where it is a custom one. */
export function fieldOf(column: Pick<Column, 'key' | 'field'>): CustomField | undefined {
  const render = column.field === undefined ? undefined : asRender(column.field.render);
  if (render !== undefined && column.field !== undefined) return { render, path: column.field.path };
  if (!isFieldKey(column.key)) return undefined;
  const spec = column.key.slice(FIELD_PREFIX.length);
  const at = spec.indexOf(':');
  const parsed = asRender(spec.slice(0, at));
  return at < 0 || parsed === undefined ? undefined : { render: parsed, path: spec.slice(at + 1) };
}
