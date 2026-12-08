import { useMemo, useState, type ReactNode } from 'react';
import { btnSecondary } from '@kubetower/ui';

import type { FlameNode } from './data';

/**
 * A flame graph of py-spy's samples, root at the top: each frame as wide as
 * the share of samples it was on the stack in. A click on a frame makes it
 * the whole width; the root, or Reset, goes back.
 */

const ROW = 18;
/** The narrowest frame drawn, as a share of the focused frame's width. */
const MIN_SHARE = 0.002;

/** Literal classes, so the stylesheet keeps them: one per file, by its name. */
const TINTS = [
  'bg-plate-amber/45',
  'bg-plate-pink/45',
  'bg-plate-violet/45',
  'bg-plate-blue/45',
  'bg-plate-teal/45',
  'bg-plate-green/45',
  'bg-plate-lime/45',
  'bg-plate-red/45',
] as const;

function tint(file: string | undefined): string {
  const key = file ?? '';
  let h = 0;
  for (let i = 0; i < key.length; i++) h = (h * 31 + key.charCodeAt(i)) | 0;
  return TINTS[Math.abs(h) % TINTS.length] ?? TINTS[0];
}

export function frameLabel(n: FlameNode): string {
  if (n.file === undefined || n.file === '') return n.name;
  return n.line === undefined || n.line === 0 ? `${n.name} (${n.file})` : `${n.name} (${n.file}:${String(n.line)})`;
}

interface Box {
  node: FlameNode;
  path: number[];
  depth: number;
  /** Left edge and width, as shares of the focused frame. */
  x: number;
  w: number;
}

/** The frames to draw under `focus`, in shares of its width, past MIN_SHARE only. */
export function layout(focus: FlameNode, basePath: number[]): Box[] {
  const out: Box[] = [];
  const total = focus.total === 0 ? 1 : focus.total;
  const walk = (n: FlameNode, path: number[], depth: number, x: number) => {
    const w = n.total / total;
    if (w < MIN_SHARE) return;
    out.push({ node: n, path, depth, x, w });
    let cx = x;
    (n.children ?? []).forEach((c, i) => {
      walk(c, [...path, i], depth + 1, cx);
      cx += c.total / total;
    });
  };
  walk(focus, basePath, 0, 0);
  return out;
}

function nodeAt(root: FlameNode, path: number[]): FlameNode {
  let n = root;
  for (const i of path) n = n.children?.[i] ?? n;
  return n;
}

export function FlameGraph({ root }: { root: FlameNode }): ReactNode {
  const [focusPath, setFocusPath] = useState<number[]>([]);
  const focus = nodeAt(root, focusPath);
  const boxes = useMemo(() => layout(focus, focusPath), [focus, focusPath]);
  const depth = boxes.reduce((d, b) => Math.max(d, b.depth), 0) + 1;
  const share = (n: FlameNode) => (root.total === 0 ? 0 : (n.total / root.total) * 100);
  return (
    <div data-flame="" className="flex flex-col gap-1">
      {focusPath.length === 0 ? null : (
        <div className="flex items-center gap-2 text-xs">
          <button type="button" data-flame-reset="" className={btnSecondary} onClick={() => setFocusPath([])}>
            Reset
          </button>
          <code className="truncate" title={frameLabel(focus)}>
            {frameLabel(focus)}
          </code>
        </div>
      )}
      <div className="relative w-full overflow-hidden rounded border border-line" style={{ height: depth * ROW }}>
        {boxes.map((b) => (
          <button
            key={b.path.join('.')}
            type="button"
            data-flame-frame={b.node.name}
            title={`${frameLabel(b.node)}\n${b.node.total.toLocaleString('en-US')} samples · ${share(b.node).toFixed(1)} %`}
            className={`absolute truncate border-r border-b border-bg px-1 text-left font-mono text-2xs leading-none ${b.depth === 0 ? 'bg-white/10' : tint(b.node.file)}`}
            style={{ left: `${String(b.x * 100)}%`, width: `${String(b.w * 100)}%`, top: b.depth * ROW, height: ROW }}
            onClick={() => setFocusPath(b.depth === 0 ? focusPath.slice(0, -1) : b.path)}
          >
            {b.depth === 0 && focusPath.length === 0 ? `all · ${root.total.toLocaleString('en-US')} samples` : b.node.name}
          </button>
        ))}
      </div>
    </div>
  );
}
